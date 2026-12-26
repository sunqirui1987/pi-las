// 本文件通过本地 TLS 验证独立测试的实际 SDK 请求和安全结果投影。
package managedagents

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// TestModelTestSession 验证固定版本、能力清空、单次消息与分页读取原会话。
func TestModelTestSession(t *testing.T) {
	var submitted atomic.Int32
	var read atomic.Int32
	client := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/agents/agent_test":
			fmt.Fprint(w, `{"id":"agent_test","version":1,"runtime":"native"}`)
		case "POST /v1/sessions":
			var input struct {
				Agent struct {
					ID      string          `json:"id"`
					Version int             `json:"version"`
					System  string          `json:"system"`
					Tools   json.RawMessage `json:"tools"`
					MCP     json.RawMessage `json:"mcp_servers"`
					Skills  json.RawMessage `json:"skills"`
				} `json:"agent"`
				Environment string `json:"environment_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Environment != "env_test" || input.Agent.ID != "agent_test" || input.Agent.Version != 1 || !strings.HasPrefix(input.Agent.System, testOutputContract) || !strings.HasSuffix(input.Agent.System, "任务判据：\n固定指令") || string(input.Agent.Tools) != "[]" || string(input.Agent.MCP) != "[]" || string(input.Agent.Skills) != "[]" {
				t.Error("会话应固定环境及版本，并显式清空继承能力")
			}
			fmt.Fprint(w, `{"id":"session_test"}`)
		case "POST /v1/sessions/session_test/events":
			submitted.Add(1)
			var body struct {
				Events []Event `json:"events"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Events) != 1 {
				t.Error("测试只应派发一条消息")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			event := body.Events[0]
			if event.Type != "user.message" || len(event.Content) != 2 || event.Content[0].Type != "text" || event.Content[0].Text != operator.ModelEpisodePrompt("固定指令").Evidence || event.Content[1].Type != "image" {
				t.Error("测试消息应包含固定说明和单张抽样画面")
			}
			fmt.Fprint(w, `{"data":[{"type":"user.message","id":"evt_user"}]}`)
		case "GET /v1/sessions/session_test/events":
			read.Add(1)
			if r.URL.Query().Get("order") != "asc" {
				t.Error("事件应按时间升序读取")
			}
			if r.URL.Query().Get("page") == "cursor_second" {
				fmt.Fprint(w, `{"data":[{"type":"agent.message","id":"evt_agent","content":[{"type":"text","text":"{\"label\":\"success\"}"}]},{"type":"session.status_idle","id":"evt_idle","stop_reason":{"type":"end_turn"}}],"next_page":null}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"type":"user.message","id":"evt_user"}],"next_page":"cursor_second"}`)
		default:
			t.Error("独立测试不应访问其他上游接口")
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	ctx := t.Context()
	session, err := client.CreateTest(ctx, "固定指令")
	if err != nil {
		t.Fatal(err)
	}
	message, err := client.SendEvidence(ctx, session, [][]byte{{0xff, 0xd8, 0xff}})
	if err != nil {
		t.Fatal(err)
	}
	label, complete, err := client.TestEvents(ctx, session, message)
	if err != nil || !complete || label != "success" || submitted.Load() != 1 || read.Load() != 2 {
		t.Fatalf("单次发送或分页查询异常：完成=%v，查询=%d，错误=%v", complete, read.Load(), err)
	}
}

// TestModelTestTerminalResults 验证 API 事件中的格式处理、异常终止与挂起不会混为一谈。
func TestModelTestTerminalResults(t *testing.T) {
	const fence = "\x60\x60\x60"
	const idle = `{"type":"session.status_idle","stop_reason":{"type":"end_turn"}}`
	const exhausted = `{"type":"session.status_idle","stop_reason":{"type":"retries_exhausted"}}`
	const overloaded = `{"type":"session.error","error":{"type":"model_overloaded_error","message":"private-upstream-detail"}}`
	const requestFailed = `{"type":"session.error","error":{"type":"model_request_failed_error","message":"private-upstream-detail"}}`
	// textEvent 包装测试标签，保留非法格式用例的原始文本。
	textEvent := func(body string) string {
		return fmt.Sprintf(`{"type":"agent.message","content":[{"type":"text","text":%q}]}`, body)
	}
	for _, tc := range []struct {
		name     string
		events   []string
		label    string
		complete bool
		code     string
	}{
		{name: "合法代码围栏", events: []string{textEvent(fence + "json\r\n{\"label\":\"unknown\"}\r\n" + fence), idle}, label: "unknown", complete: true},
		{name: "重复字段", events: []string{textEvent(`{"label":"success","label":"failure"}`), idle}, complete: true, code: "INVALID_MODEL_RESULT"},
		{name: "额外字段", events: []string{textEvent(`{"label":"success","extra":1}`), idle}, complete: true, code: "INVALID_MODEL_RESULT"},
		{name: "额外文本", events: []string{textEvent("已完成\n" + fence + "json\n{\"label\":\"success\"}\n" + fence), idle}, complete: true, code: "INVALID_MODEL_RESULT"},
		{name: "额外对象", events: []string{textEvent(`{"label":"success"}{}`), idle}, complete: true, code: "INVALID_MODEL_RESULT"},
		{name: "未知取值", events: []string{textEvent(`{"label":"yes"}`), idle}, complete: true, code: "INVALID_MODEL_RESULT"},
		{name: "未收到终态", events: []string{textEvent(`{"label":"success"}`)}},
		{name: "工具调用", events: []string{textEvent(`{"label":"success"}`), `{"type":"agent.tool_use"}`, idle}, complete: true, code: "MODEL_TOOL_NOT_ALLOWED"},
		{name: "会话终止", events: []string{textEvent(`{"label":"success"}`), `{"type":"session.status_terminated"}`}, complete: true, code: "MODEL_TURN_INCOMPLETE"},
		{name: "请求失败", events: []string{requestFailed, exhausted}, complete: true, code: "MODEL_REQUEST_FAILED"},
		{name: "负载过高", events: []string{overloaded, exhausted}, complete: true, code: "MODEL_BUSY"},
		{name: "上游自行恢复", events: []string{overloaded, textEvent(`{"label":"success"}`), idle}, label: "success", complete: true},
		{name: "暂时失败未结算", events: []string{overloaded}},
		{name: "模型拒绝", events: []string{`{"type":"agent.message","content":[{"type":"redacted"}]}`, `{"type":"session.status_idle","stop_reason":{"type":"refusal"}}`}, complete: true, code: "MODEL_REFUSED"},
		{name: "预算耗尽", events: []string{`{"type":"session.status_idle","stop_reason":{"type":"budget_reached"}}`}, complete: true, code: "MODEL_BUDGET_REACHED"},
		{name: "计费异常", events: []string{`{"type":"session.error","error":{"type":"billing_error"}}`, exhausted}, complete: true, code: "MODEL_BILLING_ERROR"},
		{name: "未知停止原因", events: []string{exhausted}, complete: true, code: "MODEL_TURN_INCOMPLETE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := mockClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"data":[{"type":"user.message","id":"evt_user"},%s]}`, strings.Join(tc.events, ","))
			})
			label, complete, err := client.TestEvents(t.Context(), "session_test", "evt_user")
			var code string
			if err != nil {
				if strings.Contains(err.Error(), "private-upstream-detail") {
					t.Fatal("诊断不得透传上游消息")
				}
				var problem *domain.Error
				if !errors.As(err, &problem) {
					t.Fatal("模型终态必须返回固定业务诊断")
				}
				code = problem.Code
			}
			if label != tc.label || complete != tc.complete || code != tc.code {
				t.Fatalf("标签=%q, 完成=%v, 错误码=%q", label, complete, code)
			}
		})
	}
}

// TestModelTestEvidenceWire 使用本地 TLS 核对内联 JPEG 派发及回显后的结果查询。
func TestModelTestEvidenceWire(t *testing.T) {
	var submissions atomic.Int32
	echo := fmt.Sprintf(
		`{"type":"user.message","id":"evt_user","content":[{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":%q}}]}`,
		strings.Repeat("A", jsonResponseLimit+4),
	)
	client := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/sessions/session_test/events" {
			t.Error("画面只能发到指定测试会话")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodGet {
			fmt.Fprintf(w, `{"data":[%s,{"type":"agent.message","content":[{"type":"text","text":"{\"label\":\"success\"}"}]},{"type":"session.status_idle","stop_reason":{"type":"end_turn"}}]}`, echo)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		submissions.Add(1)
		var request struct {
			Events []struct {
				Type    string `json:"type"`
				Content []struct {
					Type   string `json:"type"`
					Source struct {
						Type      string `json:"type"`
						MediaType string `json:"media_type"`
						Data      string `json:"data"`
					} `json:"source"`
				} `json:"content"`
			} `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Events) != 1 || len(request.Events[0].Content) != 2 {
			t.Error("需要一条包含指令和证据的消息")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		event := request.Events[0]
		image := event.Content[1]
		if event.Type != "user.message" || event.Content[0].Type != "text" || event.Content[0].Text != operator.ModelEpisodePrompt("固定指令").Evidence || image.Type != "image" || image.Source.Type != "base64" || image.Source.MediaType != "image/jpeg" || image.Source.Data != "/9j/" {
			t.Errorf("证据必须序列化为 JPEG 内联图像块：事件=%q，指令=%q，图像=%q，来源=%q，媒体=%q，长度=%d", event.Type, event.Content[0].Type, image.Type, image.Source.Type, image.Source.MediaType, len(image.Source.Data))
		}
		fmt.Fprintf(w, `{"data":[%s]}`, echo)
	})
	if _, err := client.SendEvidence(t.Context(), "session_test", nil); err == nil || submissions.Load() != 0 {
		t.Fatal("无画面时不得发送测试消息")
	}
	message, err := client.SendEvidence(t.Context(), "session_test", [][]byte{{0xff, 0xd8, 0xff}})
	if err != nil || message != "evt_user" || submissions.Load() != 1 {
		t.Fatal("未收到单次画面派发的回执", err)
	}
	label, complete, err := client.TestEvents(t.Context(), "session_test", message)
	if err != nil || !complete || label != "success" || submissions.Load() != 1 {
		t.Fatal("测试应能忽略画面回显并读取同一会话的结果", err)
	}
}
