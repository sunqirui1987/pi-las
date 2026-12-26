// 本文件提供独立模型测试的无工具会话和只读轮次恢复。
package managedagents

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/sunqirui1987/pi-las/api/domain"
)

// testEvidenceEventKey 只用于画面派发与测试事件回查，回包可能包含内联画面。
type testEvidenceEventKey struct{}

const testImageBytes = 8 << 20
const testEventResponseLimit = 12 << 20
const testOutputBytes = 256

const testOutputContract = "输出约定优先于任务判据中有关格式的要求。仅根据本条 Episode 的画面判断；只返回一个 JSON 对象，例如 {\"label\":\"unknown\"}。label 只能是 success、failure 或 unknown。证据不足时使用 unknown。不要输出解释、Markdown 或其他字段，也不要调用工具。"

// CreateTest 使用登记版本的提示词与最小输出约定，显式清空继承工具、技能和 MCP。
func (c *Client) CreateTest(ctx context.Context, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("模型算子提示词缺失")
	}
	return c.Create(ctx, testOutputContract+"\n\n任务判据：\n"+prompt, []Tool{})
}

// SendEvidence 向独立测试会话发送有界 JPEG；不接收对象链接或自定义文本。
func (c *Client) SendEvidence(ctx context.Context, session string, images [][]byte) (string, error) {
	const maxFrames = 16
	if !identifier.MatchString(session) || len(images) == 0 || len(images) > maxFrames {
		return "", errors.New("测试会话或画面数量无效")
	}
	content := []anthropic.BetaManagedAgentsUserMessageEventParamsContentUnion{{
		OfText: &anthropic.BetaManagedAgentsTextBlockParam{
			Type: anthropic.BetaManagedAgentsTextBlockTypeText,
			Text: "这是同一 Episode 的同一相机按时间顺序抽取的画面。\n" + testOutputContract,
		},
	}}
	total := 0
	for _, image := range images {
		total += len(image)
		if len(image) < 3 || image[0] != 0xff || image[1] != 0xd8 || image[2] != 0xff || total > testImageBytes {
			return "", errors.New("测试画面格式或大小无效")
		}
		content = append(content, anthropic.BetaManagedAgentsUserMessageEventParamsContentUnion{
			OfImage: &anthropic.BetaManagedAgentsImageBlockParam{
				Type: anthropic.BetaManagedAgentsImageBlockTypeImage,
				Source: anthropic.BetaManagedAgentsImageBlockSourceUnionParam{
					OfBase64: &anthropic.BetaManagedAgentsBase64ImageSourceParam{
						Type: anthropic.BetaManagedAgentsBase64ImageSourceTypeBase64,
						Data: base64.StdEncoding.EncodeToString(image), MediaType: "image/jpeg",
					},
				},
			},
		})
	}
	params := anthropic.BetaSessionEventSendParams{
		Events: []anthropic.BetaManagedAgentsEventParamsUnion{{
			OfUserMessage: &anthropic.BetaManagedAgentsUserMessageEventParams{
				Type: anthropic.BetaManagedAgentsUserMessageEventParamsTypeUserMessage, Content: content,
			},
		}},
	}
	send := context.WithValue(ctx, testEvidenceEventKey{}, true)
	result, err := c.sdk.Beta.Sessions.Events.Send(send, session, params)
	if err != nil || result == nil || len(result.Data) != 1 {
		return "", errors.New("未能确认七牛收到测试画面")
	}
	item := result.Data[0]
	if item.Type != "user.message" || !identifier.MatchString(item.ID) {
		return "", errors.New("七牛测试画面回执无法关联")
	}
	return item.ID, nil
}

// TestEvents 只从原会话读取结果。complete 表示已有确定终态；未确认时只允许回查。
func (c *Client) TestEvents(ctx context.Context, session, message string) (string, bool, error) {
	if !identifier.MatchString(session) || message != "" && !identifier.MatchString(message) {
		return "", false, errors.New("七牛测试会话或消息标识无效")
	}
	// 测试每个会话只提交一条含图消息；为回显预留 Base64 膨胀空间，不放宽助手读取。
	read := context.WithValue(ctx, testEvidenceEventKey{}, true)
	pages := c.sdk.Beta.Sessions.Events.ListAutoPaging(read, session, anthropic.BetaSessionEventListParams{
		Limit: anthropic.Int(30), Order: anthropic.BetaSessionEventListParamsOrderAsc,
	})
	var output strings.Builder
	seen := false
	validOutput := true
	var sessionErrorType string
	for count := 0; count < 120 && pages.Next(); count++ {
		raw := pages.Current()
		var event Event
		if err := json.Unmarshal([]byte(raw.RawJSON()), &event); err != nil {
			return "", false, errors.New("七牛测试事件格式异常")
		}
		switch event.Type {
		case "user.message":
			if seen || !identifier.MatchString(event.ID) || message != "" && event.ID != message {
				return "", false, errors.New("无法关联七牛测试消息")
			}
			seen = true
		case "agent.message":
			if seen && validOutput {
				validOutput = appendTestOutput(&output, event.Content)
			}
		case "session.error":
			if seen {
				// 上游可能自行恢复。只保留异常类型，等轮次终止后再判断。
				sessionErrorType = raw.AsSessionError().Error.Type
			}
		case "session.status_idle":
			if seen {
				if event.Reason == nil || event.Reason.Type != "end_turn" {
					return "", true, stoppedTestTurn(event.Reason, sessionErrorType)
				}
				label := testLabel(output.String())
				if !validOutput || label == "" {
					return "", true, invalidTestOutput()
				}
				return label, true, nil
			}
		case "agent.tool_use", "agent.custom_tool_use", "agent.mcp_tool_use":
			if seen {
				return "", true, testTurnFailure("MODEL_TOOL_NOT_ALLOWED")
			}
		case "session.status_terminated":
			if seen {
				return "", true, testTurnFailure("MODEL_TURN_INCOMPLETE")
			}
		}
	}
	if err := pages.Err(); err != nil {
		return "", false, errors.New("无法回查七牛测试事件")
	}
	return "", false, nil
}

// appendTestOutput 仅内存处理短文本，不收集附件和模型原始诊断。
func appendTestOutput(output *strings.Builder, parts []Content) bool {
	for _, part := range parts {
		if part.Type != "text" || output.Len()+len(part.Text) > testOutputBytes {
			return false
		}
		output.WriteString(part.Text)
	}
	return true
}

// testLabel 只接受单个 JSON 对象，可去除一对完整的 JSON 代码围栏；重复字段和额外内容都拒绝。
func testLabel(text string) string {
	text = strings.TrimSpace(text)
	const fence = "\x60\x60\x60"
	if opening, body, ok := strings.Cut(text, "\n"); ok && strings.TrimSuffix(opening, "\r") == fence+"json" {
		inner, ok := strings.CutSuffix(body, "\n"+fence)
		if !ok {
			return ""
		}
		text = inner
	}
	reader := json.NewDecoder(strings.NewReader(text))
	if token, err := reader.Token(); err != nil || token != json.Delim('{') {
		return ""
	}
	if token, err := reader.Token(); err != nil || token != "label" {
		return ""
	}
	var label string
	if err := reader.Decode(&label); err != nil || (label != "success" && label != "failure" && label != "unknown") {
		return ""
	}
	if token, err := reader.Token(); err != nil || token != json.Delim('}') {
		return ""
	}
	if _, err := reader.Token(); err != io.EOF {
		return ""
	}
	return label
}

// invalidTestOutput 报告 JSON 契约失败，不保留模型原文。
func invalidTestOutput() error {
	return domain.Problem("INVALID_MODEL_RESULT", "", "模型必须返回唯一字段 label，取值为 success、failure 或 unknown")
}

// stoppedTestTurn 仅区分协议已定义的终态；没有明确原因时不推断模型能力。
func stoppedTestTurn(reason *StopReason, sessionErrorType string) error {
	if reason == nil {
		return testTurnFailure("MODEL_TURN_INCOMPLETE")
	}
	switch reason.Type {
	case "requires_action":
		return testTurnFailure("MODEL_TOOL_NOT_ALLOWED")
	case "budget_reached":
		return testTurnFailure("MODEL_BUDGET_REACHED")
	case "refusal":
		return testTurnFailure("MODEL_REFUSED")
	case "retries_exhausted":
		switch sessionErrorType {
		case "model_overloaded_error", "model_rate_limited_error":
			return testTurnFailure("MODEL_BUSY")
		case "model_request_failed_error":
			return testTurnFailure("MODEL_REQUEST_FAILED")
		case "billing_error":
			return testTurnFailure("MODEL_BILLING_ERROR")
		}
	}
	return testTurnFailure("MODEL_TURN_INCOMPLETE")
}

// testTurnFailure 只传递本地诊断码，不复制上游原因或原始消息。
func testTurnFailure(code string) error {
	return domain.Problem(code, "", "七牛模型轮次未完成")
}
