package managedagents

// 本文件使用显式本地端点验证七牛适配器的请求边界与失败行为。
import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// mockClient 为本地测试端点注入测试证书，不加载真实凭证。
func mockClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	config := Config{
		BaseURL:       server.URL,
		APIKey:        "test-only-key",
		AgentID:       "agent_test",
		Version:       1,
		EnvironmentID: "env_test",
	}
	return NewClientWithTLS(config, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
}

// TestCreateRejectsIncompatibleAgent 验证智能体不符合固定配置时，绝不创建上游会话。
func TestCreateRejectsIncompatibleAgent(t *testing.T) {
	responses := map[string]string{
		"CLI":     `{"id":"agent_test","version":1,"runtime":"codex"}`,
		"版本不符":    `{"id":"agent_test","version":2,"runtime":"native"}`,
		"标识不符":    `{"id":"agent_other","version":1,"runtime":"native"}`,
		"可调用子智能体": `{"id":"agent_test","version":1,"runtime":"native","callable_agents":["agent_child"]}`,
	}
	for name, response := range responses {
		t.Run(name, func(t *testing.T) {
			client := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/agents/agent_test" || r.URL.Query().Get("version") != "1" {
					t.Error("不合规的智能体不得创建会话")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, response)
			})
			if _, err := client.Create(t.Context(), "画布指令", nil); err == nil {
				t.Fatal("应拒绝不符合固定配置的智能体")
			}
		})
	}
}

// TestSendDoesNotRepeatDelivery 验证失败后既不跟随跳转，也不重发可能已接受的消息。
func TestSendDoesNotRepeatDelivery(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var attempts atomic.Int32
			client := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				if r.URL.Path != "/v1/sessions/session_test/events" || r.Method != http.MethodPost {
					t.Error("不应跟随上游跳转")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Location", "/redirect-target")
				w.WriteHeader(status)
				fmt.Fprint(w, "private-upstream-detail")
			})
			_, err := client.Send(t.Context(), "session_test", []Event{{Type: "user.interrupt"}})
			if err == nil || strings.Contains(err.Error(), "private-upstream-detail") || attempts.Load() != 1 {
				t.Fatal("发送失败应隐藏上游原文且最多投递一次")
			}
		})
	}
}

// TestSendCorrelatesReceipts 验证回执按调用 ID 关联，乱序可接收，缺失或重复须拒绝。
func TestSendCorrelatesReceipts(t *testing.T) {
	const receiptA = `{"id":"result_a","type":"user.custom_tool_result","custom_tool_use_id":"tool_a"}`
	const receiptB = `{"id":"result_b","type":"user.custom_tool_result","custom_tool_use_id":"tool_b"}`
	const repeatedID = `{"id":"result_a","type":"user.custom_tool_result","custom_tool_use_id":"tool_b"}`
	const unknownCall = `{"id":"result_b","type":"user.custom_tool_result","custom_tool_use_id":"tool_unknown"}`
	cases := []struct {
		name    string
		data    string
		success bool
	}{
		{name: "乱序", data: receiptB + "," + receiptA, success: true},
		{name: "缺失", data: receiptA},
		{name: "重复调用", data: receiptA + "," + receiptA},
		{name: "重复回执", data: receiptA + "," + repeatedID},
		{name: "未知调用", data: receiptA + "," + unknownCall},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			client := mockClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"data":[%s]}`, test.data)
			})
			content := []Content{{Type: "text", Text: "测试结果"}}
			events := []Event{
				{Type: "user.custom_tool_result", ToolID: "tool_a", Content: content},
				{Type: "user.custom_tool_result", ToolID: "tool_b", Content: content},
			}
			receipts, err := client.Send(t.Context(), "session_test", events)
			if !test.success {
				if err == nil || receipts != nil {
					t.Fatal("回执不完整或不匹配时不能确认送达")
				}
				return
			}
			if err != nil || len(receipts) != 2 || receipts[0].ID != "result_a" || receipts[1].ID != "result_b" {
				t.Fatal("回执应按工具调用关联并恢复发送顺序")
			}
		})
	}
}

// TestOpenRejectsNonEventStream 验证普通 JSON 响应不能充当已建立的 SSE 订阅。
func TestOpenRejectsNonEventStream(t *testing.T) {
	client := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/sessions/session_test/events/stream" || r.Header.Get("Accept") != "text/event-stream" {
			t.Error("缺少七牛 SSE 路径或请求头")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[]}`)
	})
	if stream, err := client.Open(t.Context(), "session_test"); err == nil {
		stream.Close()
		t.Fatal("非 SSE 响应不能启动轮次")
	}
}
