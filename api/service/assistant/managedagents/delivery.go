package managedagents

// 事件投递使用 SDK；消费沿用仅解析允许字段的有界 SSE 读取器。
import (
	"context"
	"errors"
	"mime"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// Receipt 是七牛接受发送后的事件标识，不表示本轮已执行完成。
type Receipt struct {
	ID   string
	Type string
}

// receiptKey 以事件类型和工具调用标识关联回执，不依赖七牛返回数组的顺序。
type receiptKey struct {
	EventType string
	ToolID    string
}

// Send 只允许上行文本、工具结果和中断；回执按发送顺序返回。
func (c *Client) Send(ctx context.Context, session string, events []Event) ([]Receipt, error) {
	if !identifier.MatchString(session) || len(events) == 0 {
		return nil, errors.New("无效的七牛会话或事件")
	}
	params := anthropic.BetaSessionEventSendParams{}
	expected := make(map[receiptKey]int, len(events))
	for i, event := range events {
		item, err := encodeEvent(event)
		if err != nil {
			return nil, err
		}
		key := receiptKey{EventType: event.Type, ToolID: event.ToolID}
		if _, exists := expected[key]; exists {
			return nil, errors.New("七牛上行事件无法唯一关联回执")
		}
		expected[key] = i
		params.Events = append(params.Events, item)
	}
	result, err := c.sdk.Beta.Sessions.Events.Send(ctx, session, params)
	if err != nil || result == nil || len(result.Data) != len(events) {
		return nil, errors.New("未能确认七牛收到事件")
	}
	receipts := make([]Receipt, len(events))
	seen := make(map[string]struct{}, len(events))
	for _, item := range result.Data {
		key := receiptKey{EventType: item.Type, ToolID: item.CustomToolUseID}
		index, pending := expected[key]
		_, duplicateID := seen[item.ID]
		if !pending || duplicateID || !identifier.MatchString(item.ID) {
			return nil, errors.New("七牛事件回执与发送内容不符")
		}
		delete(expected, key)
		seen[item.ID] = struct{}{}
		receipts[index] = Receipt{ID: item.ID, Type: item.Type}
	}
	return receipts, nil
}

// encodeEvent 只将允许的单个文本块和关联标识序列化到上游。
func encodeEvent(event Event) (anthropic.BetaManagedAgentsEventParamsUnion, error) {
	var item anthropic.BetaManagedAgentsEventParamsUnion
	if event.Type == "user.interrupt" {
		item.OfUserInterrupt = &anthropic.BetaManagedAgentsUserInterruptEventParams{
			Type: anthropic.BetaManagedAgentsUserInterruptEventParamsTypeUserInterrupt,
		}
		return item, nil
	}
	if len(event.Content) != 1 || event.Content[0].Type != "text" {
		return item, errors.New("七牛上行事件必须包含一个文本块")
	}
	block := anthropic.BetaManagedAgentsTextBlockParam{Text: event.Content[0].Text}
	switch {
	case event.Type == "user.message" && event.ToolID == "":
		item.OfUserMessage = &anthropic.BetaManagedAgentsUserMessageEventParams{
			Type:    anthropic.BetaManagedAgentsUserMessageEventParamsTypeUserMessage,
			Content: []anthropic.BetaManagedAgentsUserMessageEventParamsContentUnion{{OfText: &block}},
		}
	case event.Type == "user.custom_tool_result" && identifier.MatchString(event.ToolID):
		item.OfUserCustomToolResult = &anthropic.BetaManagedAgentsUserCustomToolResultEventParams{
			Type:            anthropic.BetaManagedAgentsUserCustomToolResultEventParamsTypeUserCustomToolResult,
			CustomToolUseID: event.ToolID,
			IsError:         anthropic.Bool(event.IsError),
			Content:         []anthropic.BetaManagedAgentsUserCustomToolResultEventParamsContentUnion{{OfText: &block}},
		}
	default:
		return item, errors.New("无效的七牛上行事件")
	}
	return item, nil
}

// Open 确认建立 SSE 后才允许调用方发送用户消息。
func (c *Client) Open(ctx context.Context, session string) (*Stream, error) {
	if !identifier.MatchString(session) {
		return nil, errors.New("无效的七牛会话标识")
	}
	var resp *http.Response
	path := "v1/sessions/" + session + "/events/stream"
	if err := c.sdk.Get(ctx, path, nil, &resp, option.WithHeader("Accept", "text/event-stream")); err != nil || resp == nil {
		return nil, errors.New("无法订阅七牛事件流")
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mediaType != "text/event-stream" {
		resp.Body.Close()
		return nil, errors.New("七牛未返回有效的事件流")
	}
	return newStream(resp.Body), nil
}
