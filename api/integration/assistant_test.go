package integration_test

// 平台设置和轮次使用真实 PostgreSQL，七牛只使用显式 HTTPS 模拟。
import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/contracts"
	"gorm.io/gorm"
)

const fakeAgentKey = "mock-maas-access-credential"
const agentSettingsPath = "/internal/admin/managed-agents"
const testAgentOrigin = "https://agent.qiniuapi.com"

// bindTestAssistant 安装独立会话夹具；平台设置不接收助手绑定。
func bindTestAssistant(t *testing.T, db *gorm.DB) {
	t.Helper()
	result := db.WithContext(t.Context()).Model(&entity.AssistantSettings{}).
		Where("base_url = ?", testAgentOrigin).
		Updates(map[string]any{"agent_id": "agent_test", "version": 1, "environment_id": "env_test"})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("无法安装助手绑定夹具")
	}
}

// TestPlatformManagedAgents 验证一次配置、权限隔离和候选修订冲突。
func TestPlatformManagedAgents(t *testing.T) {
	db := newMemberTestDatabase(t)
	manager := assistantTestAccount(t, db, "manager", account.PlatformAdmin)
	outsider := assistantTestAccount(t, db, "other-editor", account.User)
	mock, upstream := mockManagedAgents(t, nil)
	routes := assembleAssistantTestRoutes(t, db, nil, upstream)
	editor := &http.Cookie{Name: auth.SessionCookie, Value: consoleToken}
	const list = "/internal/workflows"
	firstDraft := createNamedWorkflow(t, routes, list, "first-assistant")
	secondDraft := createNamedWorkflow(t, routes, list, "second-assistant")
	alpha := list + "/" + firstDraft.ID + "/assistant"
	beta := list + "/" + secondDraft.ID + "/assistant"
	before := accountCall(routes, "GET", alpha+"/status", editor, "", "")
	requireStatus(t, before, 200)
	if !strings.Contains(before.Body.String(), `"ready":false`) {
		t.Fatal("未配置前助手不应可用")
	}
	payload := encodeAssistantTest(t, assistant.SettingsInput{BaseURL: testAgentOrigin, APIKey: fakeAgentKey})
	requireStatus(t, accountCall(routes, "GET", agentSettingsPath+"/models", manager, "", ""), 404)
	requireStatus(t, accountCall(routes, "GET", "/internal/admin/operators/managed/models", editor, "", ""), 403)
	requireStatus(t, accountCall(routes, "PUT", agentSettingsPath, manager, consoleOrigin, `{"base_url":"https://agent.qiniuapi.com","default_model_id":"test/model"}`), 400)
	requireStatus(t, accountCall(routes, "GET", "/internal/admin/agentapi", manager, "", ""), 404)
	requireStatus(t, accountCall(routes, "PUT", "/internal/admin/agentapi", manager, consoleOrigin, payload), 404)
	requireStatus(t, accountCall(routes, "PUT", agentSettingsPath, editor, consoleOrigin, payload), 403)
	requireStatus(t, accountCall(routes, "PUT", agentSettingsPath, manager, "https://other.example", payload), 403)
	requireStatus(t, accountCall(routes, "GET", agentSettingsPath, editor, "", ""), 403)
	requireStatus(t, accountCall(routes, "GET", alpha+"/status", manager, "", ""), 200)
	requireStatus(t, accountCall(routes, "PUT", agentSettingsPath, manager, consoleOrigin, payload), 200)
	bindTestAssistant(t, db)
	listed := accountCall(routes, "GET", agentSettingsPath, manager, "", "")
	requireStatus(t, listed, 200)
	assertOperators(t, listed.Body.String(), []string{testAgentOrigin}, []string{"default_model_id", "agent_id", "environment_id"})
	var row entity.AssistantSettings
	if err := db.Take(&row).Error; err != nil || len(row.Credentials) == 0 || bytes.Contains(row.Credentials, []byte(fakeAgentKey)) || strings.Contains(listed.Body.String(), fakeAgentKey) {
		t.Fatal("凭证必须加密入库且不回显")
	}
	for _, path := range []string{alpha, beta} {
		status := accountCall(routes, "GET", path+"/status", editor, "", "")
		requireStatus(t, status, 200)
		if !strings.Contains(status.Body.String(), `"ready":true`) || strings.Contains(status.Body.String(), mock.URL) {
			t.Fatal("账号只能读取全平台可用状态")
		}
	}
	// 成员共享工作流，但不能读取另一人的助手轮次。
	newDraft := createNamedWorkflow(t, routes, list, "new-workflow-agent")
	newAssistant := list + "/" + newDraft.ID + "/assistant"
	requireStatus(t, accountCall(routes, "GET", newAssistant+"/status", manager, "", ""), 200)
	newTurn := beginAssistantTurn(t, routes, newAssistant, editor, assistant.TurnInput{MessageID: "new-workflow", Text: "添加读取节点", Revision: 1}, 202)
	requireStatus(t, accountCall(routes, "GET", newAssistant+"/turns/"+newTurn.ID+"/events", manager, "", ""), 404)
	assistantPreview(t, routes, newAssistant+"/turns/"+newTurn.ID+"/events", editor)
	input := assistant.TurnInput{MessageID: "same-message", Text: "添加读取数据集节点", Revision: 1}
	body := encodeAssistantTest(t, input)
	responses := parallelCalls(4, func(_ int) *httptest.ResponseRecorder {
		return accountCall(routes, "POST", alpha+"/turns", editor, consoleOrigin, body)
	})
	for _, response := range responses {
		requireStatus(t, response, 202)
		if response.Body.String() != responses[0].Body.String() {
			t.Fatal("同消息并发重试必须得到同一轮次")
		}
	}
	var first assistant.TurnRef
	if err := json.Unmarshal(responses[0].Body.Bytes(), &first); err != nil || first.ID == "" {
		t.Fatal("缺少轮次标识")
	}
	second := beginAssistantTurn(t, routes, beta, editor, input, 202)
	if second.ConversationID == first.ConversationID {
		t.Fatal("两个工作流不应使用同一对话")
	}
	firstStream := alpha + "/turns/" + first.ID + "/events"
	requireStatus(t, accountCall(routes, "GET", beta+"/turns/"+first.ID+"/events", editor, "", ""), 404)
	requireStatus(t, accountCall(routes, "GET", firstStream, outsider, "", ""), 404)
	input.ConversationID = first.ConversationID
	input.MessageID = "cross-workflow"
	beginAssistantTurn(t, routes, beta, editor, input, 404)
	candidate := assistantPreview(t, routes, firstStream, editor)
	secondCandidate := assistantPreview(t, routes, beta+"/turns/"+second.ID+"/events", editor)
	applyBody := `{"expected_revision":1}`
	requireStatus(t, accountCall(routes, "POST", alpha+"/candidates/"+candidate+"/apply", outsider, consoleOrigin, applyBody), 404)
	changed := call(routes, "PUT", list+"/"+firstDraft.ID+"/draft", consoleToken, consoleOrigin, "manual-edit", `{"revision":1,"graph":{"nodes":[],"edges":[]}}`)
	requireStatus(t, changed, 200)
	requireStatus(t, accountCall(routes, "POST", alpha+"/candidates/"+candidate+"/apply", editor, consoleOrigin, applyBody), 409)
	applied := accountCall(routes, "POST", beta+"/candidates/"+secondCandidate+"/apply", editor, consoleOrigin, applyBody)
	requireStatus(t, applied, 200)
	var draft workflow.Draft
	if json.Unmarshal(applied.Body.Bytes(), &draft) != nil || draft.Revision != 2 || len(draft.Graph.Nodes) != 1 {
		t.Fatal("应用候选未提交预期的新草稿")
	}
	requireStatus(t, accountCall(routes, "POST", beta+"/candidates/"+secondCandidate+"/apply", editor, consoleOrigin, applyBody), 200)
	otherOrigin := encodeAssistantTest(t, assistant.SettingsInput{BaseURL: "https://agent.sufyapi.com"})
	requireStatus(t, accountCall(routes, "PUT", agentSettingsPath, manager, consoleOrigin, otherOrigin), 400)
	requireStatus(t, accountCall(routes, "GET", firstStream, editor, "", ""), 200)
	updated := encodeAssistantTest(t, assistant.SettingsInput{BaseURL: testAgentOrigin, APIKey: "replacement-test-key"})
	requireStatus(t, accountCall(routes, "PUT", agentSettingsPath, manager, consoleOrigin, updated), 200)
	input.Revision = 2
	input.ConversationID = second.ConversationID
	beginAssistantTurn(t, routes, beta, editor, input, 409)
}

// checkAssistantRegistration 核对 SDK 创建请求、工具白名单、参数声明及继承能力清理。
func checkAssistantRegistration(t *testing.T, r *http.Request) bool {
	t.Helper()
	var body struct {
		Agent struct {
			Type       string            `json:"type"`
			ID         string            `json:"id"`
			Version    int               `json:"version"`
			System     string            `json:"system"`
			MCPServers []json.RawMessage `json:"mcp_servers"`
			Skills     []json.RawMessage `json:"skills"`
			Tools      []struct {
				Type        string         `json:"type"`
				Name        string         `json:"name"`
				InputSchema map[string]any `json:"input_schema"`
			} `json:"tools"`
		} `json:"agent"`
		Environment string          `json:"environment_id"`
		Resources   json.RawMessage `json:"resources"`
		VaultIDs    json.RawMessage `json:"vault_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error("无法读取会话创建请求")
		return false
	}
	agent := body.Agent
	if agent.Type != "agent_with_overrides" || agent.ID != "agent_test" || agent.Version != 1 || agent.System == "" || body.Environment != "env_test" {
		t.Error("会话未固定智能体版本、环境和本地指令")
		return false
	}
	if agent.MCPServers == nil || len(agent.MCPServers) != 0 || agent.Skills == nil || len(agent.Skills) != 0 || body.Resources != nil || body.VaultIDs != nil {
		t.Error("会话不应继承 MCP 或技能，也不应挂载资源或 Vault")
		return false
	}
	expected := map[string]any{
		"get_context":    map[string]any{},
		"list_operators": map[string]any{"query": "pi.dataset_read"},
		"propose_changes": map[string]any{
			"base_revision": 1,
			"operations":    []any{map[string]any{"op": "connect", "from": "reader.output", "to": "target.input"}},
		},
	}
	for _, tool := range agent.Tools {
		valid, exists := expected[tool.Name]
		if tool.Type != "custom" || !exists {
			t.Error("会话注册了多余或重复工具")
			return false
		}
		delete(expected, tool.Name)
		schema, err := contracts.Compile(tool.InputSchema)
		if err != nil || schema.Validate(valid) != nil || schema.Validate(map[string]any{"account_id": "ignored"}) == nil {
			t.Error("工具声明必须接受预期参数且拒绝外部指定身份")
			return false
		}
	}
	if len(expected) != 0 {
		t.Error("会话未注册完整本地工具")
		return false
	}
	return true
}

// checkAssistantToolResults 核对每个阻塞调用都拿到关联回执，未注册工具只返回错误。
func checkAssistantToolResults(t *testing.T, events []managedagents.Event) {
	t.Helper()
	want := []string{"tool_context", "tool_catalog", "tool_forbidden", "tool_1"}
	var ids []string
	for _, event := range events {
		ids = append(ids, event.ToolID)
		if event.Type != "user.custom_tool_result" || len(event.Content) != 1 || event.IsError != (event.ToolID == "tool_forbidden") {
			t.Error("工具结果消息或错误标记无效")
			continue
		}
		if event.ToolID == "tool_1" && !strings.Contains(event.Content[0].Text, "candidate_id") {
			t.Error("候选工具未返回预览标识")
		}
	}
	if !slices.Equal(ids, want) {
		t.Error("未按阻塞事件 ID 返回工具结果")
	}
}

// assistantTestAccount 写入固定测试 Cookie 的摘要。
func assistantTestAccount(t *testing.T, db *gorm.DB, id, role string) *http.Cookie {
	t.Helper()
	token := digest("assistant-fixture/" + id)
	key := digest(token)
	expiry := time.Now().Add(time.Hour)
	user := entity.User{ID: id, Name: id, Email: id + "@example.test", Role: role, AuthKey: &key, AuthExpiresAt: &expiry, PasswordHash: []byte("unused")}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.SessionCookie, Value: token}
}

// encodeAssistantTest 序列化测试请求，不输出请求内容。
func encodeAssistantTest(t *testing.T, input any) string {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// beginAssistantTurn 通过真实内部路由开始一轮。
func beginAssistantTurn(t *testing.T, routes http.Handler, path string, cookie *http.Cookie, input assistant.TurnInput, status int) assistant.TurnRef {
	t.Helper()
	response := accountCall(routes, "POST", path+"/turns", cookie, consoleOrigin, encodeAssistantTest(t, input))
	requireStatus(t, response, status)
	var turn assistant.TurnRef
	if status == 202 && (json.Unmarshal(response.Body.Bytes(), &turn) != nil || turn.ID == "") {
		t.Fatal("缺少已接受轮次信息")
	}
	return turn
}

// assistantPreview 验证 SSE 续读跳过进度，随后得到候选和终态。
func assistantPreview(t *testing.T, routes http.Handler, path string, cookie *http.Cookie) string {
	t.Helper()
	response := accountCall(routes, "GET", path+"?after=1", cookie, "", "")
	requireStatus(t, response, 200)
	var candidate string
	var done bool
	for _, line := range strings.Split(response.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event assistant.Event
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event) != nil {
			t.Fatal("本地 SSE 返回了无效数据")
		}
		if event.Kind == "preview" {
			candidate = event.CandidateID
		}
		if event.Kind == "done" {
			done = true
		}
	}
	if strings.Contains(response.Body.String(), "id: 1\n") || candidate == "" || !done {
		t.Fatal("未收到续读候选或成功终态")
	}
	return candidate
}

// agentToolGate 让测试在七牛收到用户消息后控制工具请求何时到达。
type agentToolGate struct {
	messages   chan<- struct{}
	resume     <-chan struct{}
	results    atomic.Int32
	interrupts atomic.Int32
}

// mockManagedAgents 模拟官方发送回执、工具等待和结束事件；gate 非空时暂停工具事件。
func mockManagedAgents(t *testing.T, gate *agentToolGate) (*httptest.Server, assistant.UpstreamFactory) {
	t.Helper()
	var next atomic.Int32
	var sessions sync.Map
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != fakeAgentKey {
			t.Error("未使用统一平台凭证")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/v1/agents/agent_test" && r.Method == http.MethodGet {
			if r.URL.Query().Get("version") != "1" {
				t.Error("必须读取已配置的固定版本")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"agent_test","version":1,"runtime":"native"}`)
			return
		}
		if r.URL.Path == "/v1/sessions" && r.Method == "POST" {
			if !checkAssistantRegistration(t, r) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			id := fmt.Sprintf("session_%d", next.Add(1))
			sessions.Store(id, make(chan managedagents.Event, 16))
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
			return
		}
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) < 5 {
			w.WriteHeader(404)
			return
		}
		found, ok := sessions.Load(parts[3])
		if !ok {
			w.WriteHeader(404)
			return
		}
		queue := found.(chan managedagents.Event)
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/events/stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			stream := http.NewResponseController(w)
			if stream.Flush() != nil {
				return
			}
			for {
				select {
				case <-r.Context().Done():
					return
				case event := <-queue:
					data, err := json.Marshal(event)
					if err != nil {
						t.Error("无法编码模拟事件")
						return
					}
					if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil || stream.Flush() != nil {
						return
					}
					if gate != nil && event.Type == "user.message" {
						select {
						case gate.messages <- struct{}{}:
						case <-r.Context().Done():
							return
						}
						select {
						case <-gate.resume:
						case <-r.Context().Done():
							return
						}
					}
				}
			}
		}
		var payload struct {
			Events []managedagents.Event `json:"events"`
		}
		if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Events) == 0 {
			w.WriteHeader(400)
			return
		}
		event := payload.Events[0]
		switch event.Type {
		case "user.message":
			event.ID = "message_1"
			event.Sequence = 1
			queue <- event
			proposal := `{"base_revision":1,"operations":[{"op":"add_node","node":{"id":"reading","operator_id":"pi.dataset_read","version":"2"}}]}`
			queue <- managedagents.Event{Sequence: 2, Type: "agent.custom_tool_use", ID: "tool_context", Name: "get_context", Input: json.RawMessage("{}")}
			queue <- managedagents.Event{Sequence: 3, Type: "agent.custom_tool_use", ID: "tool_catalog", Name: "list_operators", Input: json.RawMessage(`{"query":"pi.dataset_read"}`)}
			queue <- managedagents.Event{Sequence: 4, Type: "agent.custom_tool_use", ID: "tool_forbidden", Name: "apply_changes", Input: json.RawMessage("{}")}
			queue <- managedagents.Event{Sequence: 5, Type: "agent.custom_tool_use", ID: "tool_1", Name: "propose_changes", Input: json.RawMessage(proposal)}
			queue <- managedagents.Event{Sequence: 6, Type: "session.status_idle", Reason: &managedagents.StopReason{Type: "requires_action", IDs: []string{"tool_context", "tool_catalog", "tool_forbidden", "tool_1"}}}
			payload.Events[0] = event
		case "user.custom_tool_result":
			if gate != nil {
				gate.results.Add(1)
			}
			checkAssistantToolResults(t, payload.Events)
			for i := range payload.Events {
				payload.Events[i].ID = fmt.Sprintf("result_%d", i)
			}
			queue <- managedagents.Event{Sequence: 7, Type: "agent.message", Content: []managedagents.Content{{Type: "text", Text: "已生成候选，请查看预览。"}}}
			queue <- managedagents.Event{Sequence: 8, Type: "session.status_idle", Reason: &managedagents.StopReason{Type: "end_turn"}}
		case "user.interrupt":
			if gate != nil {
				gate.interrupts.Add(1)
			}
			payload.Events[0].ID = "interrupt_1"
		default:
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string][]managedagents.Event{"data": payload.Events}); err != nil {
			t.Error("无法发送模拟接收回执")
		}
	}))
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	return server, func(connection assistant.Connection) *managedagents.Client {
		config := managedagents.Config{BaseURL: server.URL, APIKey: connection.APIKey, AgentID: connection.AgentID, Version: connection.Version, EnvironmentID: connection.EnvironmentID}
		return managedagents.NewClientWithTLS(config, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
	}
}
