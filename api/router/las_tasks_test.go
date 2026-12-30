// 本文件通过真实路由、PostgreSQL 和显式 LAS 传输替身检查配置、派发和接管。
package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
)

const (
	lasSettingsPath = "/internal/admin/las-connection"
	lasSecret       = "las-credential-fixture"
	lasSettingsBody = `{"las_default_api_key":"` + lasSecret + `"}`
	lasOriginalID   = "upstream-only-fixture"
)

// lasResolver 为文档内的公开示例媒体返回固定公网地址，测试不访问公网。
type lasResolver struct{}

// LookupNetIP 仅模拟 LAS 示例域名的 DNS。
func (lasResolver) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	if host == "las-ai-cn-beijing-online.tos-cn-beijing.volces.com." {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	return annotationResolver{}.LookupNetIP(ctx, network, host)
}

// TestLASAdminIsolation 验证密钥仅回填给管理员，损坏的凭证可重新配置。
func TestLASAdminIsolation(t *testing.T) {
	routes, db, admin, first, _ := permissionsFixture(t)
	seedTokens(t, db)
	member := loginCookie(t, routes, first.Email, account.Member)
	var logs bytes.Buffer
	logger := logging.New(&logs)
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	// checkForm 校验管理员回填结果及浏览器保护，不将响应正文写入测试日志。
	checkForm := func(method, body, want string) {
		t.Helper()
		response := accountCall(logged, method, lasSettingsPath, admin, consoleOrigin, body)
		requireStatus(t, response, http.StatusOK)
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Fatal("密钥配置响应须禁用缓存并限制同源访问")
		}
		var settings struct {
			Configured bool   `json:"configured"`
			APIKey     string `json:"las_default_api_key"`
		}
		if json.Unmarshal(response.Body.Bytes(), &settings) != nil || settings.Configured != (want != "") || settings.APIKey != want {
			t.Fatal("管理员配置页应回填已保存且可解密的密钥")
		}
	}
	checkForm(http.MethodGet, "", "")
	checkForm(http.MethodPut, lasSettingsBody, lasSecret)
	requireStatus(t, accountCall(logged, http.MethodPut, lasSettingsPath, admin, "https://other.example.test", lasSettingsBody), http.StatusForbidden)
	for _, body := range []string{`{}`, `{"las_default_api_key":"invalid key"}`, `{"las_default_api_key":"abc","base_url":"https://other.example.test"}`} {
		requireStatus(t, accountCall(logged, http.MethodPut, lasSettingsPath, admin, consoleOrigin, body), http.StatusBadRequest)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		denied := accountCall(logged, method, lasSettingsPath, member, consoleOrigin, "")
		client := call(logged, method, lasSettingsPath, publicToken, consoleOrigin, "", "")
		requireStatus(t, denied, http.StatusForbidden)
		requireStatus(t, client, http.StatusUnauthorized)
		if strings.Contains(denied.Body.String(), lasSecret) || strings.Contains(client.Body.String(), lasSecret) {
			t.Fatal("拒绝响应不得包含火山密钥")
		}
	}
	checkForm(http.MethodGet, "", lasSecret)
	var row entity.LASConnection
	if err := db.WithContext(t.Context()).Where("workspace_id = ?", domain.WorkspaceID).Take(&row).Error; err != nil || len(row.Credentials) == 0 || bytes.Contains(row.Credentials, []byte(lasSecret)) {
		t.Fatal("LAS 凭证必须按工作台加密")
	}
	// 密文损坏时不回显旧密钥，管理员仍可保存替换值。
	result := db.WithContext(t.Context()).Model(&entity.LASConnection{}).
		Where("workspace_id = ? AND revision = ?", domain.WorkspaceID, row.Revision).
		Update("credentials", []byte("unreadable-fixture"))
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("无法构造 LAS 凭证损坏夹具")
	}
	checkForm(http.MethodGet, "", "")
	checkForm(http.MethodPut, `{"las_default_api_key":" replacement-fixture "}`, "replacement-fixture")
	checkForm(http.MethodGet, "", "replacement-fixture")
	if !strings.Contains(logs.String(), "las.settings_credentials_unreadable") || strings.Contains(logs.String(), lasSecret) || strings.Contains(logs.String(), "replacement-fixture") {
		t.Fatal("凭证异常必须可排查，日志不得记录密钥")
	}
}

// lasResponse 构造带有固定敏感标记的模拟上游响应。
func lasResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

// TestLASQueueRecovery 验证两个算子只派发一次、原号续查、用途隔离及连接轮换。
func TestLASQueueRecovery(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	var logs bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&logs))
	var current operator.TaskDefinition
	var submits, polls int
	var taskID string
	client := &http.Client{Transport: annotationTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+lasSecret || r.Header.Get("Content-Type") != "application/json" {
			t.Fatal("LAS 认证或内容类型错误")
		}
		var body struct {
			ID      string          `json:"operator_id"`
			Version string          `json:"operator_version"`
			Data    json.RawMessage `json:"data"`
			Task    string          `json:"task_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID != current.ID || body.Version != "v1" {
			t.Fatal("上游请求未绑定当前算子和版本")
		}
		switch r.URL.String() {
		case "https://operator.las.cn-beijing.volces.com/api/v1/submit":
			submits++
			var task entity.OperatorTask
			err := db.WithContext(ctx).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, taskID).Take(&task).Error
			if err != nil || !task.Dispatched || task.UpstreamID != "" || bytes.Contains(task.Input, []byte(lasSecret)) {
				t.Fatal("派发前必须提交检查点，库中输入不得保存外发密钥")
			}

			if body.Task != "" || len(body.Data) == 0 || bytes.Contains(body.Data, []byte(lasSecret)) {
				t.Fatal("LAS 密钥只允许出现在认证头")
			}
			return lasResponse(200, `{"metadata":{"task_id":"`+lasOriginalID+`","task_status":"PENDING","business_code":"0"}}`), nil
		case "https://operator.las.cn-beijing.volces.com/api/v1/poll":
			polls++
			if body.Task != lasOriginalID || body.Data != nil {
				t.Fatal("恢复时不能重发输入或替换上游编号")
			}
			if polls == 1 {
				return lasResponse(503, privateModelError), nil
			}
			if polls == 2 {
				return lasResponse(200, `{"metadata":{"task_id":"`+lasOriginalID+`","task_status":"RUNNING","business_code":"0"}}`), nil
			}
			return lasResponse(200, `{"metadata":{"task_id":"`+lasOriginalID+`","task_status":"COMPLETED","business_code":"0"},"data":`+string(current.ExampleOutput)+`}`), nil
		default:
			t.Fatal("LAS 不得访问其他端点")
			return nil, context.Canceled
		}
	})}
	routes, pool := assembleVideoTaskRoutes(t, db, nil, client, lasResolver{})
	mono := depth.Definition()
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "missing-las", mono.ID, string(mono.ExampleInput), true), http.StatusForbidden)
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", lasSettingsBody), http.StatusOK)
	definitions := []operator.TaskDefinition{mono, precheck.Definition()}
	for _, def := range definitions {
		current = def
		polls = 0
		data := string(def.ExampleInput)
		requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "confirm-"+def.ID, def.ID, data, false), http.StatusBadRequest)
		accepted := submitOperator(routes, memberOperators, consoleToken, "run-"+def.ID, def.ID, data, true)
		taskID = taskReceipt(t, accepted, 202, "PENDING").Metadata.ID
		replay := submitOperator(routes, memberOperators, consoleToken, "run-"+def.ID, def.ID, data, true)
		if replay.Body.String() != accepted.Body.String() {
			t.Fatal("同键应重放原受理回执")
		}
		runQueuedStep(t, ctx, pool)
		// 重新装配执行器，仅依靠 PostgreSQL 中的原任务编号恢复。
		routes, pool = assembleVideoTaskRoutes(t, db, nil, client, lasResolver{})
		for range 3 {
			taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, def.ID, taskID), 200, "RUNNING")
			expireTaskClock(t, db, taskID, "next_poll_at")
			runQueuedStep(t, ctx, pool)
		}
		receipt := taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, def.ID, taskID), 200, "COMPLETED")
		if len(receipt.Data) == 0 || polls != 3 || bytes.Contains(receipt.Data, []byte(lasOriginalID)) {
			t.Fatal("回执须返回业务结果并隐藏上游编号")
		}
		requireStatus(t, pollOperator(routes, clientOperators, publicToken, def.ID, taskID), 404)
		if !strings.Contains(logs.String(), accepted.Header().Get(handler.RequestIDHeader)) || !strings.Contains(logs.String(), taskID) {
			t.Fatal("后台结算必须能关联请求和平台任务")
		}
	}
	if submits != 2 || !strings.Contains(logs.String(), "operator.poll_retry") || !strings.Contains(logs.String(), "upstream_unavailable") {
		t.Fatal("临时故障只允许重查，并记录安全原因")
	}
	for _, private := range []string{lasSecret, lasOriginalID, privateModelError, "board-03", "29c06e48", "black_screen_10s"} {
		if strings.Contains(logs.String(), private) {
			t.Fatal("LAS 日志泄露密钥、地址、样本或上游正文")
		}
	}
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", `{"ark_api_key":"rotated-ark"}`), 400)
	for _, def := range definitions {
		detail := call(routes, "GET", memberOperators+"/"+def.ID, consoleToken, consoleOrigin, "", "")
		requireStatus(t, detail, 200)
		if strings.Contains(detail.Body.String(), `"availability"`) {
			t.Fatal("详情不应出现算子启用状态")
		}
	}
	current = mono
	receipt := taskReceipt(t, submitOperator(routes, clientOperators, publicToken, "ordinary", mono.ID, string(mono.ExampleInput), false), 202, "PENDING")
	taskID = receipt.Metadata.ID
	runQueuedStep(t, ctx, pool)
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", `{"las_default_api_key":"rotated-las"}`), 200)
	expireTaskClock(t, db, taskID, "next_poll_at")
	runQueuedStep(t, ctx, pool)
	failed := taskReceipt(t, pollOperator(routes, clientOperators, publicToken, mono.ID, taskID), 200, "FAILED")
	if failed.Metadata.Code != "NO_ALLOWED_ROUTE" || submits != 3 || polls != 3 {
		t.Fatal("轮换 LAS 连接后禁止改用新连接续查")
	}
	requireStatus(t, submitOperator(routes, clientOperators, publicToken, "new-connection", mono.ID, string(mono.ExampleInput), false), 202)
}

// TestLASDispatchFailures 覆盖提交结果未知和上游明确拒绝的不同处置。
func TestLASDispatchFailures(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	calls := 0
	client := &http.Client{Transport: annotationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		return lasResponse(401, privateModelError), nil
	})}
	routes, pool := assembleVideoTaskRoutes(t, db, nil, client, lasResolver{})
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", `{"las_default_api_key":"`+lasSecret+`"}`), 200)
	data := string(precheck.Definition().ExampleInput)
	id := precheck.ID
	for i, code := range []string{"MODEL_RESULT_UNKNOWN", "OPERATOR_FAILED"} {
		accepted := submitOperator(routes, memberOperators, consoleToken, "failure-"+code, id, data, true)
		task := taskReceipt(t, accepted, 202, "PENDING")
		runQueuedStep(t, t.Context(), pool)
		requireIdleQueue(t, t.Context(), pool)
		result := taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, id, task.Metadata.ID), 200, "FAILED")
		if calls != i+1 || result.Metadata.Code != code || strings.Contains(result.Metadata.Message, privateModelError) {
			t.Fatal("上游失败分类或本次派发次数错误")
		}
	}
}
