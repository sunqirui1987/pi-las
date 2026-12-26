package store

// 候选只保存结构化图；明确确认后经同一事务应用到草稿。
import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Append 在活跃轮次中原子写入安全事件与关联候选。
func (r *AssistantRepository) Append(ctx context.Context, turn assistant.Turn, event assistant.Event, candidate *assistant.Candidate) error {
	return r.database.Transaction(ctx, func(ctx context.Context) error {
		conversation, err := r.lockConversation(ctx, turn)
		if err != nil {
			return err
		}
		if conversation.ActiveTurn != turn.ID {
			return domain.Problem("CONFLICT", "turn_id", "助手轮次已结束")
		}
		current, err := r.Turn(ctx, turn.Scope, turn.ID)
		if err != nil {
			return err
		}
		if candidate != nil {
			graph, err := json.Marshal(candidate.Graph)
			if err != nil {
				return err
			}
			row := entity.AssistantCandidate{Project: turn.Scope.Project, ID: candidate.ID, TurnID: turn.ID, State: assistant.Preview, Graph: graph}
			if err := r.database.Session(ctx).Create(&row).Error; err != nil {
				return databaseError("保存助手候选", err)
			}
		}
		return r.changeTurn(ctx, current, assistant.Running, event)
	})
}

// Candidate 锁定当前用户的候选并原子保存确认结果；回调不得调用外部服务。
func (r *AssistantRepository) Candidate(ctx context.Context, scope assistant.Scope, id string, change func(context.Context, assistant.Candidate) (assistant.Candidate, error)) (assistant.Candidate, error) {
	var updated assistant.Candidate
	err := r.database.Transaction(ctx, func(ctx context.Context) error {
		db := r.database.Session(ctx)
		owned := db.Model(&entity.AssistantTurn{}).Select("id").Where("project = ? AND workflow_id = ? AND user_id = ?", scope.Project, scope.Workflow, scope.User)
		var row entity.AssistantCandidate
		err := db.Where("project = ? AND id = ? AND turn_id IN (?)", scope.Project, id, owned).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return notFound("candidate_id")
		}
		if err != nil {
			return databaseError("锁定助手候选", err)
		}
		turn, err := r.Turn(ctx, scope, row.TurnID)
		if err != nil {
			return err
		}
		current := assistant.Candidate{ID: row.ID, State: row.State, Revision: turn.Revision}
		if err := json.Unmarshal(row.Graph, &current.Graph); err != nil {
			return err
		}
		if len(row.Result) > 0 {
			if err := json.Unmarshal(row.Result, &current.Result); err != nil {
				return err
			}
		}
		updated, err = change(ctx, current)
		if err != nil || updated.State == current.State {
			return err
		}
		values := map[string]any{"state": updated.State}
		if updated.State == assistant.Applied {
			result, err := json.Marshal(updated.Result)
			if err != nil {
				return err
			}
			values["result"] = json.RawMessage(result)
		}
		result := db.Model(&entity.AssistantCandidate{}).Where("project = ? AND id = ? AND state = ?", scope.Project, id, current.State).Updates(values)
		return requireAssistantChange(result, "更新助手候选")
	})
	return updated, err
}
