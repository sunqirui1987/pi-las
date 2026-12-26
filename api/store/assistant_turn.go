package store

// 本文件负责轮次接受、对话串行化和状态更新；事务不等待上游。
import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AssistantRepository 使用共享事务维护助手会话、轮次和候选。
type AssistantRepository struct {
	database *Database
}

// NewAssistantRepository 使用工作流仓储共享的事务上下文。
func NewAssistantRepository(database *Database) *AssistantRepository {
	return &AssistantRepository{database: database}
}

// Begin 原子接受轮次；同一对话的行锁保护上游顺序与归属。
func (r *AssistantRepository) Begin(ctx context.Context, turn assistant.Turn, revision string) (assistant.TurnRef, assistant.Conversation, bool, error) {
	var ref assistant.TurnRef
	var conversation assistant.Conversation
	accepted := false
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		db := r.database.Session(ctx)
		// 首次发送的对话 ID 由服务端派生。同一消息的并发请求锁住同一新对话。
		if turn.NewConversation {
			row := entity.AssistantConversation{
				Project:            turn.Scope.Project,
				ID:                 turn.ConversationID,
				WorkflowID:         turn.Scope.Workflow,
				UserID:             turn.Scope.User,
				ConnectionRevision: revision,
			}
			if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return databaseError("登记助手对话", err)
			}
		}
		row, err := r.lockConversation(ctx, turn)
		if err != nil {
			return err
		}
		previous, err := r.Turn(ctx, turn.Scope, turn.ID)
		if err == nil {
			if previous.Digest != turn.Digest {
				return domain.Problem("CONFLICT", "message", "同一消息标识不能发送不同内容")
			}
			ref = previous.TurnRef
			return nil
		}
		var problem *domain.Error
		if !errors.As(err, &problem) || problem.Code != "NOT_FOUND" {
			return err
		}
		if row.ConnectionRevision != revision || row.Closed {
			return domain.Problem("CONFLICT", "conversation_id", "请新开对话，原对话已关闭或平台配置已更新")
		}
		if row.ActiveTurn != "" {
			active, err := r.Turn(ctx, turn.Scope, row.ActiveTurn)
			if err != nil {
				return err
			}
			if time.Now().After(active.Deadline) {
				return domain.Problem("CONFLICT", "conversation_id", "原对话已超时，请新开对话")
			}
			return domain.Problem("CONFLICT", "conversation_id", "请等待当前一轮结束")
		}
		events, err := json.Marshal(turn.Events)
		if err != nil {
			return err
		}
		record := entity.AssistantTurn{
			Project:        turn.Scope.Project,
			ID:             turn.ID,
			ConversationID: turn.ConversationID,
			WorkflowID:     turn.Scope.Workflow,
			UserID:         turn.Scope.User,
			Revision:       turn.Revision,
			Digest:         turn.Digest,
			Deadline:       turn.Deadline,
			State:          turn.State,
			Events:         events,
		}
		inserted := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&record)
		if inserted.Error != nil {
			return databaseError("登记助手轮次", inserted.Error)
		}
		if inserted.RowsAffected != 1 {
			return domain.Problem("CONFLICT", "message", "消息标识已被使用")
		}
		if err := r.changeConversation(ctx, turn, map[string]any{"active_turn": turn.ID}); err != nil {
			return err
		}
		ref = turn.TurnRef
		conversation = assistant.Conversation{Upstream: row.Upstream, Sequence: row.Sequence}
		accepted = true
		return nil
	})
	return ref, conversation, accepted && err == nil, err
}

// Turn 只取同一用户在同一工作流的轮次，不暴露其他人的对话是否存在。
func (r *AssistantRepository) Turn(ctx context.Context, scope assistant.Scope, id string) (assistant.Turn, error) {
	var row entity.AssistantTurn
	err := r.database.Session(ctx).Where("project = ? AND workflow_id = ? AND user_id = ? AND id = ?", scope.Project, scope.Workflow, scope.User, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return assistant.Turn{}, notFound("turn_id")
	}
	if err != nil {
		return assistant.Turn{}, databaseError("读取助手轮次", err)
	}
	turn := assistant.Turn{
		TurnRef:  assistant.TurnRef{ID: row.ID, ConversationID: row.ConversationID},
		Scope:    scope,
		Digest:   row.Digest,
		Deadline: row.Deadline,
		State:    row.State,
		Revision: row.Revision,
	}
	if err := json.Unmarshal(row.Events, &turn.Events); err != nil {
		return assistant.Turn{}, errors.New("助手轮次事件损坏")
	}
	return turn, nil
}

// Bind 仅在轮次仍活跃时记录外部会话，停止后不允许继续发送消息。
func (r *AssistantRepository) Bind(ctx context.Context, turn assistant.Turn, upstream string) error {
	result := r.conversation(ctx, turn).Where("active_turn = ? AND upstream = ''", turn.ID).Update("upstream", upstream)
	return requireAssistantChange(result, "绑定上游对话")
}

// Finish 在一个事务内结束轮次、附加终态事件并释放或关闭会话。
func (r *AssistantRepository) Finish(ctx context.Context, turn assistant.Turn, state string, sequence int64, event assistant.Event) (assistant.Conversation, error) {
	var stopped assistant.Conversation
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		conversation, err := r.lockConversation(ctx, turn)
		if err != nil {
			return err
		}
		if conversation.ActiveTurn != turn.ID {
			return nil
		}
		current, err := r.Turn(ctx, turn.Scope, turn.ID)
		if err != nil {
			return err
		}
		if err := r.changeTurn(ctx, current, state, event); err != nil {
			return err
		}
		if err := r.changeConversation(ctx, turn, map[string]any{"active_turn": "", "closed": state != assistant.Done, "sequence": sequence}); err != nil {
			return err
		}
		if state == assistant.Stopped {
			stopped = assistant.Conversation{Upstream: conversation.Upstream, Revision: conversation.ConnectionRevision}
		}
		return nil
	})
	return stopped, err
}

// lockConversation 串行化同一对话的消息接受、事件和结束，避免迟到事件覆盖终态。
func (r *AssistantRepository) lockConversation(ctx context.Context, turn assistant.Turn) (entity.AssistantConversation, error) {
	var row entity.AssistantConversation
	err := r.conversation(ctx, turn).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, notFound("conversation_id")
	}
	if err != nil {
		return row, databaseError("锁定助手对话", err)
	}
	return row, nil
}

// conversation 限定平台配置之外的所有数据仍属于原项目、工作流及用户。
func (r *AssistantRepository) conversation(ctx context.Context, turn assistant.Turn) *gorm.DB {
	scope := turn.Scope
	return r.database.Session(ctx).Model(&entity.AssistantConversation{}).
		Where("project = ? AND workflow_id = ? AND user_id = ? AND id = ?", scope.Project, scope.Workflow, scope.User, turn.ConversationID)
}

// changeConversation 在对话锁保护下更新明确的状态列。
func (r *AssistantRepository) changeConversation(ctx context.Context, turn assistant.Turn, values map[string]any) error {
	return requireAssistantChange(r.conversation(ctx, turn).Updates(values), "更新助手对话")
}

// changeTurn 只允许向活跃轮次写入；事件序号是数组位置加一。
func (r *AssistantRepository) changeTurn(ctx context.Context, turn assistant.Turn, state string, event assistant.Event) error {
	events, err := json.Marshal(append(turn.Events, event))
	if err != nil {
		return err
	}
	scope := turn.Scope
	result := r.database.Session(ctx).Model(&entity.AssistantTurn{}).
		Where("project = ? AND workflow_id = ? AND user_id = ? AND id = ? AND state = ?", scope.Project, scope.Workflow, scope.User, turn.ID, assistant.Running).
		Updates(map[string]any{"state": state, "events": events})
	return requireAssistantChange(result, "更新助手轮次")
}

// requireAssistantChange 拒绝停止后到达的写入及未满足更新条件的操作。
func requireAssistantChange(result *gorm.DB, action string) error {
	if result.Error != nil {
		return databaseError(action, result.Error)
	}
	if result.RowsAffected != 1 {
		return domain.Problem("CONFLICT", "turn_id", "助手轮次已不再接受修改")
	}
	return nil
}
