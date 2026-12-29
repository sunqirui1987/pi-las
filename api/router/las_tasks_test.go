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
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/depth"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/precheck"
	"github.com/sunqirui1987/pi-las/api/service/operator/las/privacy"
)

const (
	lasSettingsPath = "/internal/admin/las-connection"
	lasSecret       = "las-credential-fixture"
	arkSecret       = "ark-credential-fixture"
	lasSettingsBody = `{"las_default_api_key":"` + lasSecret + `","ark_api_key":"` + arkSecret + `"}`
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

// TestLASAdminIsolation 验证工作台成员、客户令牌和跨原点请求无法读取或更换配置。
func TestLASAdminIsolation(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := assembleTaskRoutes(t, db, nil)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		requireStatus(t, call(routes, method, lasSettingsPath, consoleToken, consoleOrigin, "", lasSettingsBody), http.StatusForbidden)
		requireStatus(t, call(routes, method, lasSettingsPath, publicToken, consoleOrigin, "", lasSettingsBody), http.StatusUnauthorized)
	}
	promoteFixtureActor(t, db)
	requireStatus(t, call(routes, http.MethodPut, lasSettingsPath, consoleToken, "https://other.example.test", "", lasSettingsBody), http.StatusForbidden)
	for _, body := range []string{`{}`, `{"las_default_api_key":"invalid key"}`, `{"las_default_api_key":"abc","base_url":"https://other.example.test"}`} {
		requireStatus(t, call(routes, http.MethodPut, lasSettingsPath, consoleToken, consoleOrigin, "", body), http.StatusBadRequest)
	}
	for _, method := range []string{http.MethodPut, http.MethodGet} {
		response := call(routes, method, lasSettingsPath, consoleToken, consoleOrigin, "", lasSettingsBody)
		requireStatus(t, response, http.StatusOK)
		if response.Header().Get("Cache-Control") != "no-store" || strings.TrimSpace(response.Body.String()) != `{"configured":true,"ark_configured":true}` {
			t.Fatal("管理员只能读取不可缓存的配置状态")
		}
	}
	var row entity.LASConnection
	if err := db.WithContext(t.Context()).Where("workspace_id = ?", domain.WorkspaceID).Take(&row).Error; err != nil || len(row.Credentials) == 0 || bytes.Contains(row.Credentials, []byte(lasSecret)) || bytes.Contains(row.Credentials, []byte(arkSecret)) {
		t.Fatal("LAS 与方舟凭证必须按工作台加密")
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

// TestLASQueueRecovery 验证三个算子只派发一次、原号续查、用途隔离及连接轮换。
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
			if err != nil || !task.Dispatched || task.UpstreamID != "" || bytes.Contains(task.Input, []byte(arkSecret)) || bytes.Contains(task.Input, []byte(lasSecret)) {
				t.Fatal("派发前必须提交检查点，库中输入不得保存外发密钥")
			}

			if body.Task != "" || len(body.Data) == 0 || bytes.Contains(body.Data, []byte(arkSecret)) {
				t.Fatal("普通预检、打码和深度示例不能注入方舟密钥")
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
	blur := privacy.Definition()
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "missing-las", blur.ID, string(blur.ExampleInput), true), http.StatusForbidden)
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", lasSettingsBody), http.StatusOK)
	definitions := []operator.TaskDefinition{blur, depth.Definition(), precheck.Definition()}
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
	if submits != 3 || !strings.Contains(logs.String(), "operator.poll_retry") || !strings.Contains(logs.String(), "upstream_unavailable") {
		t.Fatal("临时故障只允许重查，并记录安全原因")
	}
	for _, private := range []string{lasSecret, arkSecret, lasOriginalID, privateModelError, "board-03", "your-bucket", "black_screen_10s"} {
		if strings.Contains(logs.String(), private) {
			t.Fatal("LAS 日志泄露密钥、地址、样本或上游正文")
		}
	}
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", `{"ark_api_key":"rotated-ark"}`), 200)
	for _, def := range definitions {
		detail := call(routes, "GET", memberOperators+"/"+def.ID, consoleToken, consoleOrigin, "", "")
		requireStatus(t, detail, 200)
		if strings.Contains(detail.Body.String(), `"availability"`) {
			t.Fatal("重配后详情不应出现算子启用状态")
		}
	}
	current = blur
	receipt := taskReceipt(t, submitOperator(routes, clientOperators, publicToken, "ordinary", blur.ID, string(blur.ExampleInput), false), 202, "PENDING")
	taskID = receipt.Metadata.ID
	runQueuedStep(t, ctx, pool)
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", `{"las_default_api_key":"rotated-las"}`), 200)
	expireTaskClock(t, db, taskID, "next_poll_at")
	runQueuedStep(t, ctx, pool)
	failed := taskReceipt(t, pollOperator(routes, clientOperators, publicToken, blur.ID, taskID), 200, "FAILED")
	if failed.Metadata.Code != "NO_ALLOWED_ROUTE" || submits != 4 || polls != 3 {
		t.Fatal("轮换 LAS 连接后禁止改用新连接续查")
	}
	requireStatus(t, submitOperator(routes, clientOperators, publicToken, "new-connection", blur.ID, string(blur.ExampleInput), false), 202)
}

// TestLASDispatchFailures 覆盖缺少方舟授权、提交结果未知和上游明确拒绝的不同处置。
func TestLASDispatchFailures(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	calls := 0
	client := &http.Client{Transport: annotationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(raw, []byte(arkSecret)) || !bytes.Contains(raw, []byte(`"preset_checks":[]`)) {
			t.Fatal("自定义规则需注入方舟密钥并保留显式空预设")
		}
		if calls == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		return lasResponse(401, privateModelError), nil
	})}
	routes, pool := assembleVideoTaskRoutes(t, db, nil, client, lasResolver{})
	requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", `{"las_default_api_key":"`+lasSecret+`"}`), 200)
	const data = `{"inputs":[{"type":"input_video","video_uri":"tos://bucket/example.mp4"}],"preset_checks":[],"custom_checks":[{"type":"occlusion","options":[{"name":"cover","query":"画面是否遮挡？"}]}]}`
	id := precheck.Definition().ID
	for i, code := range []string{"NO_ALLOWED_ROUTE", "MODEL_RESULT_UNKNOWN", "OPERATOR_FAILED"} {
		if i == 1 {
			requireStatus(t, call(routes, "PUT", lasSettingsPath, consoleToken, consoleOrigin, "", lasSettingsBody), 200)
		}
		accepted := submitOperator(routes, memberOperators, consoleToken, "failure-"+code, id, data, true)
		task := taskReceipt(t, accepted, 202, "PENDING")
		runQueuedStep(t, t.Context(), pool)
		requireIdleQueue(t, t.Context(), pool)
		result := taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, id, task.Metadata.ID), 200, "FAILED")
		if calls != i || result.Metadata.Code != code || strings.Contains(result.Metadata.Message, privateModelError) {
			t.Fatal("上游失败分类或本次派发次数错误")
		}
	}
}
