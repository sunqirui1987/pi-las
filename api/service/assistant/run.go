package assistant

// 本文件消费单轮上游事件。只确认已接受的用户消息，未知投递不重发。
import (
	"context"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

const maxUpstreamEvents = 2000
const maxToolCalls = 24

// run 在订阅后提交消息，以七牛返回的消息 ID 分隔会话历史与本轮事件。
func (s *Service) run(ctx context.Context, turn Turn, conversation Conversation, draft workflow.Draft, input TurnInput, connection Connection) (int64, error) {
	ctx, err := s.checkOutbound(ctx, turn, connection.Revision)
	if err != nil {
		return 0, err
	}
	client := s.upstream(connection)
	session := conversation.Upstream
	if session == "" {
		session, err = client.Create(ctx, canvasSystem, canvasTools())
		if err != nil {
			return 0, err
		}
		if err := s.repository.Bind(ctx, turn, session); err != nil {
			return 0, err
		}
	}
	stream, err := client.Open(ctx, session)
	if err != nil {
		return 0, err
	}
	defer stream.Close()
	ctx, err = s.checkOutbound(ctx, turn, connection.Revision)
	if err != nil {
		return 0, err
	}
	posted, err := client.Send(ctx, session, []managedagents.Event{message("user.message", input.Text)})
	if err != nil {
		return 0, err
	}
	sequence := conversation.Sequence
	seenMessage := false
	calls := make(map[string]managedagents.Event)
	for count := 0; count < maxUpstreamEvents; count++ {
		event, err := stream.Next()
		if err != nil {
			return sequence, err
		}
		if event.Sequence <= sequence {
			continue
		}
		sequence = event.Sequence
		if !seenMessage {
			seenMessage = event.ID == posted[0].ID && event.Type == posted[0].Type
			continue
		}
		switch event.Type {
		case "agent.message":
			if err := s.recordMessage(ctx, turn, event, connection.APIKey); err != nil {
				return sequence, err
			}
		case "agent.custom_tool_use":
			if event.ID == "" || len(calls) >= maxToolCalls {
				return sequence, errors.New("无效的工具标识或工具数量超限")
			}
			if _, exists := calls[event.ID]; !exists {
				calls[event.ID] = event
			}
		case "agent.tool_use", "agent.mcp_tool_use":
			return sequence, errors.New("七牛返回了未授权的工具调用")
		case "session.status_idle":
			if event.Reason == nil {
				return sequence, errors.New("七牛未说明停止原因")
			}
			switch event.Reason.Type {
			case "end_turn":
				return sequence, nil
			case "requires_action":
				toolContext, err := s.checkOutbound(ctx, turn, connection.Revision)
				if err != nil {
					return sequence, err
				}
				if err := s.replyToTools(toolContext, client, session, turn, draft, input, calls, event.Reason.IDs, connection.Revision); err != nil {
					return sequence, err
				}
			default:
				return sequence, errors.New("七牛未完成本轮")
			}
		case "session.status_terminated":
			return sequence, errors.New("七牛会话已终止")
		}
	}
	return sequence, errors.New("七牛事件超过本轮处理上限")
}

// checkOutbound 在对话和工具外发前重新检查轮次、连接修订与成员权限。
func (s *Service) checkOutbound(ctx context.Context, turn Turn, revision string) (context.Context, error) {
	current, err := s.repository.Turn(ctx, turn.Scope, turn.ID)
	if err != nil || current.State != Running {
		return ctx, errors.New("助手轮次已不再接受输入")
	}
	connection, err := s.settings.Connection(ctx)
	if err != nil || connection.Revision != revision {
		return ctx, errors.New("平台AI智能体配置已更新")
	}
	identity, err := s.workspace.ResolveWorkspace(ctx, turn.Scope.User, turn.Scope.Project)
	if err != nil {
		return ctx, err
	}
	ctx = auth.WithIdentity(ctx, identity)
	_, err = authz.Require(ctx, authz.EditWorkflow)
	return ctx, err
}

// recordMessage 只保存有界纯文本。含疑似敏感内容的整条回答不展示。
func (s *Service) recordMessage(ctx context.Context, turn Turn, event managedagents.Event, apiKey string) error {
	var content strings.Builder
	for _, block := range event.Content {
		if block.Type != "text" {
			continue
		}
		if content.Len()+len(block.Text) > 8000 {
			return s.repository.Append(ctx, turn, Event{Kind: "message", Text: "这条回答太长，未展示。请让助手分段回答。"}, nil)
		}
		content.WriteString(block.Text)
	}
	value := strings.TrimSpace(content.String())
	if value == "" {
		return nil
	}
	if unsafeText.MatchString(value) || (apiKey != "" && strings.Contains(value, apiKey)) {
		value = "这条回答含疑似敏感内容，未展示。"
	}
	return s.repository.Append(ctx, turn, Event{Kind: "message", Text: value}, nil)
}

// replyToTools 只处理停止原因引用的当前轮次工具。已回传的调用不会再次执行。
func (s *Service) replyToTools(ctx context.Context, client *managedagents.Client, session string, turn Turn, draft workflow.Draft, input TurnInput, calls map[string]managedagents.Event, ids []string, revision string) error {
	if len(ids) == 0 || len(ids) > maxToolCalls {
		return errors.New("七牛未返回有效的工具等待列表")
	}
	results := make([]managedagents.Event, 0, len(ids))
	for _, id := range ids {
		call, exists := calls[id]
		if !exists {
			return errors.New("七牛工具调用缺失")
		}
		if call.Type == "" {
			continue
		}
		result, err := s.toolResult(ctx, turn, draft, input, call)
		if err != nil {
			return err
		}
		results = append(results, result)
		calls[id] = managedagents.Event{}
	}
	if len(results) == 0 {
		return nil
	}
	ctx, err := s.checkOutbound(ctx, turn, revision)
	if err != nil {
		return err
	}
	_, err = client.Send(ctx, session, results)
	return err
}
