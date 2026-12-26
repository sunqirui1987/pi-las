package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
)

const turnTimeout = 2 * time.Minute

// unsafeText 拦截链接、密钥、绝对路径和地址；结构化工具不会外发参数值或样本。
// turnIdentifier 限制浏览器提交的对话与消息引用。
var turnIdentifier = regexp.MustCompile("^[A-Za-z0-9_-]{1,160}$")

var unsafeText = regexp.MustCompile(`(?i)(://|www\.|\b[a-z0-9-]+\.(local|internal|localhost|lan|test|com|cn|net|org)\b|\blocalhost\b|(?:[0-9]{1,3}\.){3}[0-9]{1,3}|(?:[0-9a-f]{1,4}:){2,}[0-9a-f:]+|authorization|bearer\s|api[_ -]?key|access[_ -]?key|secret[_ -]?key|password|signature=|token=|签名链接|[a-z0-9_+/=-]{36,}|(?:^|\s)[~/\\][^\s])`)

// Start 保留一轮检查点后才调用外部服务；浏览器断线不会重复触发提交。
func (s *Service) Start(ctx context.Context, id string, input TurnInput) (TurnRef, error) {
	scope, err := editScope(ctx, id)
	if err != nil {
		return TurnRef{}, err
	}
	input.Text = strings.TrimSpace(input.Text)
	if (input.ConversationID != "" && !turnIdentifier.MatchString(input.ConversationID)) || !turnIdentifier.MatchString(input.MessageID) || len(input.Text) == 0 || len(input.Text) > 4000 || len(input.Selection) > 32 || input.Revision < 1 {
		return TurnRef{}, domain.Problem("INVALID_INPUT", "message", "请填写 4000 字节以内的需求及有效草稿修订")
	}
	if unsafeText.MatchString(input.Text) {
		return TurnRef{}, domain.Problem("INVALID_INPUT", "text", "请移除地址、密钥、路径及其他敏感内容后再发送")
	}
	draft, err := s.workflows.Draft(ctx, id)
	if err != nil {
		return TurnRef{}, err
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return TurnRef{}, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	turnID := fmt.Sprintf("turn_%x", sha256.Sum256([]byte(scope.Workflow+"/"+scope.User+"/"+input.MessageID)))
	previous, err := s.repository.Turn(ctx, scope, turnID)
	if err == nil {
		if digest != previous.Digest {
			return TurnRef{}, domain.Problem("CONFLICT", "message", "同一消息标识不能发送不同内容")
		}
		return previous.TurnRef, nil
	}
	if !isMissing(err) {
		return TurnRef{}, err
	}
	if draft.Revision != input.Revision {
		return TurnRef{}, draftConflict()
	}
	connection, err := s.settings.Connection(ctx)
	if err != nil {
		return TurnRef{}, err
	}
	if !connection.Ready {
		return TurnRef{}, Unavailable()
	}
	if err := s.reserve(); err != nil {
		return TurnRef{}, err
	}
	conversationID := input.ConversationID
	if conversationID == "" {
		conversationID = "chat_" + strings.TrimPrefix(turnID, "turn_")
	}
	turn := Turn{
		NewConversation: input.ConversationID == "",
		TurnRef:         TurnRef{ID: turnID, ConversationID: conversationID},
		Scope:           scope, Digest: digest, Revision: draft.Revision, Deadline: time.Now().Add(turnTimeout), State: Running,
		Events: []Event{{Kind: "progress", Text: "正在连接画布助手…"}},
	}
	ref, conversation, accepted, err := s.repository.Begin(ctx, turn, conversationRevision(connection.Revision))
	if !accepted || err != nil {
		s.release()
		return ref, err
	}
	identity, _ := auth.FromContext(ctx)
	work, cancel := context.WithDeadline(auth.WithIdentity(s.lifecycle, identity), turn.Deadline)
	s.registerTurn(turn, cancel)
	go func() {
		defer s.release()
		defer s.cancelTurn(turn)
		sequence, err := s.run(work, turn, conversation, draft, input, connection)
		finish, stop := context.WithTimeout(context.WithoutCancel(work), 3*time.Second)
		defer stop()
		state := Done
		event := Event{Kind: "done"}
		if err != nil {
			state = Failed
			event = Event{Kind: "error", Text: "助手未能完成这轮。请检查AI智能体配置，或新开对话后重试。"}
		}
		if _, err := s.repository.Finish(finish, turn, state, sequence, event); err != nil {
			slog.Warn("保存助手终态失败", "turn_id", turn.ID)
		}
	}()
	return ref, nil
}

// Events 返回本轮有序状态，读取不创建对话或启动外部请求。
func (s *Service) Events(ctx context.Context, id, turnID string) (Turn, error) {
	scope, err := editScope(ctx, id)
	if err != nil {
		return Turn{}, err
	}
	if _, err := s.workflows.Draft(ctx, id); err != nil {
		return Turn{}, err
	}
	turn, err := s.repository.Turn(ctx, scope, turnID)
	if err != nil {
		return Turn{}, err
	}
	if turn.State == Running && time.Now().After(turn.Deadline) {
		event := Event{Kind: "error", Text: "本轮已超时，请新开对话。"}
		if _, err := s.repository.Finish(ctx, turn, Failed, 0, event); err != nil {
			return Turn{}, err
		}
		return s.repository.Turn(ctx, scope, turnID)
	}
	return turn, nil
}

// Stop 先禁止迟到结果再通知上游；若上游请求失败仍保持本地终态。
func (s *Service) Stop(ctx context.Context, id, turnID string) error {
	turn, err := s.Events(ctx, id, turnID)
	if err != nil || turn.State != Running {
		return err
	}
	conversation, err := s.repository.Finish(ctx, turn, Stopped, 0, Event{Kind: "done", Text: "已停止本轮"})
	if err != nil {
		return err
	}
	s.cancelTurn(turn)
	if conversation.Upstream == "" {
		return nil
	}
	connection, err := s.settings.Connection(ctx)
	if err != nil {
		return err
	}
	if conversationRevision(connection.Revision) != conversation.Revision {
		return domain.Problem("CONFLICT", "conversation_id", "本地已停止，平台配置已更换，无法通知旧连接")
	}
	if _, err := s.upstream(connection).Send(ctx, conversation.Upstream, []managedagents.Event{{Type: "user.interrupt"}}); err != nil {
		return domain.Problem("ASSISTANT_UNAVAILABLE", "", "本地已停止，未能确认上游收到中断")
	}
	return nil
}

// message 只生成文本类事件，不构造外部工具权限或执行参数。
func message(kind, value string) managedagents.Event {
	return managedagents.Event{Type: kind, Content: []managedagents.Content{{Type: "text", Text: value}}}
}

// isMissing 区分资源不存在与真实仓储故障。
func isMissing(err error) bool {
	var problem *domain.Error
	return errors.As(err, &problem) && problem.Code == "NOT_FOUND"
}

// draftConflict 阻止基于旧草稿创建或应用候选。
func draftConflict() error {
	return domain.Problem("CONFLICT", "revision", "草稿已变化，请按最新修订重新生成建议")
}
