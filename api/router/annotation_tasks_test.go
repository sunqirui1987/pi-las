// 本文件验证三个场景通过真实路由独立受理，并使用模型替身执行。
package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/store"
)

const (
	objectTask        = "embodied_object_recognition"
	actionTask        = "embodied_action_timeline"
	sopTask           = "embodied_sop_timeline"
	fixtureVideo      = "https://video.example.test/sample.mp4?signature=fixture_signature"
	otherFixtureVideo = "https://other.example.test/sample.mp4?signature=other_fixture_signature"
	fixtureModelKey   = "fixture-model-key-not-for-production"
	privateModelError = "private-upstream-error-fixture"
	fixtureVideoInput = `"video_url":"` + fixtureVideo + `","model_name":"fixture-model"`
)

// annotationTransport 模拟一次模型交换；测试不会外发样本或凭证。
type annotationTransport func(*http.Request) (*http.Response, error)

// RoundTrip 使用当前测试明确配置的模型应答。
func (r annotationTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return r(request)
}

// interruptedAnnotationBody 模拟收到部分正文后读写预算耗尽，不向外发请求。
type interruptedAnnotationBody struct{}

// Read 返回一段不可发布的部分响应及超时错误。
func (interruptedAnnotationBody) Read(out []byte) (int, error) {
	return copy(out, privateModelError), context.DeadlineExceeded
}

// Close 结束替身响应，无底层网络资源。
func (interruptedAnnotationBody) Close() error {
	return nil
}

// annotationResolver 通过固定的 DNS 应答覆盖多来源和不可达情况，无需联网。
type annotationResolver struct{}

// LookupNetIP 返回测试定义的应答，不查询本机 DNS。
func (annotationResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	public := netip.MustParseAddr("8.8.8.8")
	switch host {
	case "video.example.test.", "other.example.test.":
		return []netip.Addr{public}, nil
	case "mixed.example.test.":
		return []netip.Addr{public, netip.MustParseAddr("10.20.30.40")}, nil
	default:
		return nil, errors.New("fixture DNS failure")
	}
}

// TestIndependentVideoAnnotations 覆盖各自的公开契约、模型调用、终态和回执范围。
func TestIndependentVideoAnnotations(t *testing.T) {
	db := newMemberTestDatabase(t)
	connections, err := store.NewModelConnectionRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	status := http.StatusOK
	rejectionBody := privateModelError
	var summary string
	var prompt string
	var requests []string
	var logs bytes.Buffer
	var replaceResponse func(*http.Request) (*http.Response, error)
	client := &http.Client{Transport: annotationTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		if strings.Count(logs.String(), "operator.dispatch_recorded") != calls {
			t.Fatal("模型收到请求前必须已提交本次派发标记")
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			return nil, err
		}
		entries := strings.Split(strings.TrimSpace(logs.String()), "\n")
		if len(entries) < 4 || !strings.Contains(entries[len(entries)-3], `"msg":"operator.execution_started"`) ||
			!strings.Contains(entries[len(entries)-2], `"msg":"operator.dispatch_recorded"`) {
			t.Fatal("执行开始与派发检查点必须先于模型请求")
		}
		requestLog := entries[len(entries)-1]
		var event map[string]any
		if err := json.Unmarshal([]byte(requestLog), &event); err != nil {
			t.Fatal(err)
		}
		requestSummary, ok := event["request"].(map[string]any)
		if !ok || event["msg"] != "operator.upstream_request_started" || event["task_id"] == nil || event["request_id"] == nil ||
			requestSummary["method"] != http.MethodPost || requestSummary["endpoint"] != "/chat/completions" || requestSummary["body_bytes"] != float64(len(body)) ||
			!strings.Contains(requestLog, `"authorization":"[REDACTED]"`) ||
			!strings.Contains(requestLog, `"messages[].content[].video_url.fps"`) {
			t.Fatal("出站前必须记录可按任务关联的脱敏请求结构")
		}
		if request.URL.String() != "https://model.example.test/v1/chat/completions" || request.Header.Get("Authorization") != "Bearer "+fixtureModelKey || request.Method != http.MethodPost {
			t.Fatal("模型请求未使用已配置的推理地址和服务端凭证")
		}
		if !strings.Contains(string(body), prompt) {
			t.Fatal("请求未应用该场景的提示规则")
		}
		requests = append(requests, string(body))
		if replaceResponse != nil {
			return replaceResponse(request)
		}
		if status != http.StatusOK {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(rejectionBody)), Header: make(http.Header)}, nil
		}
		response := fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%s}}],"video_metadata":{"duration":6.1,"width":640,"height":480},"usage":{"prompt_tokens":32,"completion_tokens":12,"total_tokens":44,"prompt_tokens_details":{"cached_tokens":0}}}`, mustJSONText(t, summary))
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(response)), Header: make(http.Header)}, nil
	})}
	routes, tasks := assembleVideoTaskRoutes(t, db, nil, client, annotationResolver{})
	ctx := logging.WithLogger(t.Context(), slog.New(slog.NewJSONHandler(&logs, nil)))
	submit := func(id, endpoint, key, fields string, confirm bool) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"operator_id":%q,"confirm_external":%t,"data":{%s}}`, id, confirm, fields)
		token := consoleToken
		if endpoint == clientOperators {
			token = publicToken
			body = fmt.Sprintf(`{"operator_id":%q,"data":{%s}}`, id, fields)
		}
		return call(routes, http.MethodPost, endpoint+"/submit", token, consoleOrigin, key, body)
	}
	const objectInput = fixtureVideoInput + `,"view":"fixed_camera"`
	const actionInput = fixtureVideoInput + `,"start":1,"end":3,"fps":2,"media_resolution":"high","reasoning_effort":"low","clip_context":"long","prompt_context":"Pick"`
	const sopInput = `"video_url":"` + otherFixtureVideo + `","model_name":"another-video-model","candidates":["放下盒子"]`
	detail := call(routes, http.MethodGet, memberOperators+"/"+objectTask, consoleToken, consoleOrigin, "", "")
	requireStatus(t, detail, http.StatusOK)
	if strings.Contains(detail.Body.String(), `"test_blocker"`) || strings.Contains(detail.Body.String(), `"availability"`) {
		t.Fatal("详情不应包含启用状态，由提交接口判断连接是否可用")
	}
	missing := submit(objectTask, memberOperators, "not-configured", objectInput, true)
	requireStatus(t, missing, http.StatusForbidden)
	if calls != 0 || !strings.Contains(missing.Body.String(), `"code":"NO_ALLOWED_ROUTE"`) || !strings.Contains(missing.Body.String(), "未配置模型连接") {
		t.Fatal("缺少模型连接应在受理时明确拒绝，且不调用模型")
	}
	if _, err := connections.Save(t.Context(), domain.WorkspaceID, modelconnection.Update{BaseURL: "https://model.example.test/v1", APIKey: fixtureModelKey}); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, submit(actionTask, memberOperators, "no-consent", actionInput, false), http.StatusBadRequest)
	requireStatus(t, submit(sopTask, memberOperators, "no-candidates", fixtureVideoInput, true), http.StatusBadRequest)
	requireStatus(t, submit(objectTask, memberOperators, "bad-view", fixtureVideoInput+`,"view":"unsupported"`, true), http.StatusBadRequest)
	requireStatus(t, submit(objectTask, memberOperators, "private-url", `"video_url":"https://127.0.0.1/video.mp4","model_name":"fixture-model","view":"head_mounted"`, true), http.StatusForbidden)
	requireStatus(t, submit(actionTask, memberOperators, "bad-window", fixtureVideoInput+`,"start":3,"end":2`, true), http.StatusBadRequest)
	for _, scenario := range []struct{ host, message, reason string }{
		{"mixed.example.test", "不能指向回环、私网或保留地址", "video_non_public_address"},
		{"missing.example.test", "视频域名无法解析", "video_dns_unavailable"},
	} {
		fields := strings.ReplaceAll(objectInput, "video.example.test", scenario.host)
		receipt := taskReceipt(t, submit(objectTask, memberOperators, scenario.host, fields, true), http.StatusAccepted, "PENDING")
		runQueuedStep(t, ctx, tasks)
		result := taskReceipt(t, annotationPoll(routes, memberOperators, consoleToken, objectTask, receipt.Metadata.ID), http.StatusOK, "FAILED")
		if calls != 0 || result.Metadata.Code != "NO_ALLOWED_ROUTE" || !strings.Contains(result.Metadata.Message, scenario.message) {
			t.Fatal("解析失败应在外发前结算，并保留可操作的原因")
		}
		if !strings.Contains(logs.String(), scenario.reason) || !strings.Contains(logs.String(), receipt.Metadata.ID) {
			t.Fatal("媒体失败应通过任务编号定位原因")
		}
	}
	caseTable := []struct{ id, fields, expected, instruction string }{
		{objectTask, objectInput, `{"objects":[{"category":"盒子","instances":[{"id":"obj_001","name":"纸盒","description":"白色","interactions":[{"start":1,"end":2,"arm":"right_arm","evidence":"夹爪抬起纸盒"}]}]}]}`, "单路固定机位（fixed_camera）"},
		{actionTask, actionInput, `{"task_description":"移动纸盒","segments":[{"start":1,"end":2,"skill":"Pick","description":"拿起纸盒","subtask":"夹起纸盒"}]}`, "动作词表"},
		{sopTask, sopInput, `{"segments":[{"start":2,"end":3,"description":"放下盒子"}]}`, "候选 SOP 清单"},
	}
	for i, scenario := range caseTable {
		summary, prompt = scenario.expected, scenario.instruction
		receipt := taskReceipt(t, submit(scenario.id, memberOperators, "run-"+scenario.id, scenario.fields, true), http.StatusAccepted, "PENDING")
		runQueuedStep(t, ctx, tasks)
		result := taskReceipt(t, annotationPoll(routes, memberOperators, consoleToken, scenario.id, receipt.Metadata.ID), http.StatusOK, "COMPLETED")
		if !strings.Contains(requests[i], `"response_format":{"type":"json_object"}`) {
			t.Fatal("模型请求必须指定 JSON 对象输出")
		}
		if calls != i+1 || !strings.Contains(logs.String(), receipt.Metadata.ID) {
			t.Fatal("独立运行应只调用一次模型并留下任务关联编号")
		}
		if !strings.Contains(logs.String(), "operator.upstream_body_received") || !strings.Contains(logs.String(), "output_bytes") {
			t.Fatal("需区分完整响应与已保存结果，并记录各自大小")
		}
		var data struct {
			Summary    string  `json:"final_summary"`
			Resolution string  `json:"resolution"`
			Duration   float64 `json:"video_duration"`
			Usage      []struct {
				Usage map[string]int `json:"token_usage"`
			} `json:"token_usages"`
		}
		if json.Unmarshal(result.Data, &data) != nil || data.Summary != summary || data.Resolution != "640x480" || data.Duration != 6.1 || len(data.Usage) != 1 || data.Usage[0].Usage["total_tokens"] != 44 {
			t.Fatal("未按当前场景返回结构化结果和模型报告的用量")
		}
		if cached, ok := data.Usage[0].Usage["cached_tokens"]; !ok || cached != 0 {
			t.Fatal("模型明确报告的零用量应与缺省区分")
		}
		requireStatus(t, annotationPoll(routes, clientOperators, publicToken, scenario.id, receipt.Metadata.ID), http.StatusNotFound)
	}
	for _, field := range []string{`"fps":2`, `"start":1`, `"end":3`, `"media_resolution":"high"`, `"reasoning_effort":"low"`, "较远的上下文"} {
		if !strings.Contains(requests[1], field) {
			t.Fatalf("推理请求漏传参数 %s", field)
		}
	}
	if !strings.Contains(requests[0], fixtureVideo) || !strings.Contains(requests[2], otherFixtureVideo) {
		t.Fatal("不同公网域名应无需登记，并保持原视频链接及签名参数")
	}
	if !strings.Contains(requests[0], `"model":"fixture-model"`) || !strings.Contains(requests[2], `"model":"another-video-model"`) {
		t.Fatal("同一连接应转发各请求选定的模型名")
	}
	for _, value := range []string{fixtureModelKey, "fixture_signature", "纸盒", "model.example.test", "mixed.example.test", "10.20.30.40"} {
		if strings.Contains(logs.String(), value) {
			t.Fatal("执行日志包含样本、凭证或地址")
		}
	}
	summary = caseTable[1].expected
	prompt = caseTable[2].instruction
	bad := taskReceipt(t, submit(sopTask, clientOperators, "wrong-scenario", sopInput, false), http.StatusAccepted, "PENDING")
	runQueuedStep(t, ctx, tasks)
	failure := taskReceipt(t, annotationPoll(routes, clientOperators, publicToken, sopTask, bad.Metadata.ID), http.StatusOK, "FAILED")
	if failure.Metadata.Code != "OPERATOR_OUTPUT_INVALID" || calls != 4 {
		t.Fatal("其他场景的输出不能用于本算子")
	}
	if !strings.Contains(logs.String(), "validate_video_result") || !strings.Contains(logs.String(), "invalid_annotation") {
		t.Fatal("标注校验失败应保留安全的故障阶段和原因")
	}
	// 客户 API 和在线测试共用动作契约，缺少子任务不能当作成功结果或触发自动重试。
	prompt = `\"subtask\":`
	summary = strings.Replace(caseTable[1].expected, `,"subtask":"夹起纸盒"`, "", 1)
	incomplete := taskReceipt(t, submit(actionTask, clientOperators, "missing-subtask", actionInput, false), http.StatusAccepted, "PENDING")
	runQueuedStep(t, ctx, tasks)
	rejectedAction := taskReceipt(t, annotationPoll(routes, clientOperators, publicToken, actionTask, incomplete.Metadata.ID), http.StatusOK, "FAILED")
	if rejectedAction.Metadata.Code != "OPERATOR_OUTPUT_INVALID" || rejectedAction.Data != nil {
		t.Fatal("缺失指令的动作段不能进入客户回执")
	}
	summary = caseTable[1].expected
	complete := taskReceipt(t, submit(actionTask, clientOperators, "with-subtask", actionInput, false), http.StatusAccepted, "PENDING")
	runQueuedStep(t, ctx, tasks)
	approvedAction := taskReceipt(t, annotationPoll(routes, clientOperators, publicToken, actionTask, complete.Metadata.ID), http.StatusOK, "COMPLETED")
	var actionData struct {
		Summary string `json:"final_summary"`
	}
	if json.Unmarshal(approvedAction.Data, &actionData) != nil || actionData.Summary != summary {
		t.Fatal("客户回执丢失子任务指令")
	}
	prompt = caseTable[2].instruction
	status = http.StatusServiceUnavailable
	uncertain := taskReceipt(t, submit(sopTask, clientOperators, "unknown-result", sopInput, false), http.StatusAccepted, "PENDING")
	runQueuedStep(t, ctx, tasks)
	failure = taskReceipt(t, annotationPoll(routes, clientOperators, publicToken, sopTask, uncertain.Metadata.ID), http.StatusOK, "FAILED")
	requireIdleQueue(t, ctx, tasks)
	if failure.Metadata.Code != "MODEL_RESULT_UNKNOWN" || calls != 7 {
		t.Fatal("模型故障结果未知时不能派发第二次")
	}
	for _, exchange := range []struct {
		reason, code, hint string
		response           *http.Response
		err                error
	}{
		{"response_header_timeout", "MODEL_RESULT_UNKNOWN", "未收到响应头", nil, context.DeadlineExceeded},
		{"response_body_timeout", "MODEL_RESULT_UNKNOWN", "读取结果超时", &http.Response{StatusCode: http.StatusOK, Body: interruptedAnnotationBody{}}, nil},
		{"model_output_truncated", "OPERATOR_OUTPUT_INVALID", "输出上限", &http.Response{
			StatusCode: http.StatusOK,
			Body: io.NopCloser(strings.NewReader(
				`{"choices":[{"finish_reason":"length","message":{"content":"` + privateModelError + `"}}]}`)),
		}, nil},
	} {
		queued := taskReceipt(t, submit(sopTask, clientOperators, exchange.reason, sopInput, false), http.StatusAccepted, "PENDING")
		replaceResponse = func(request *http.Request) (*http.Response, error) {
			deadline, ok := request.Context().Deadline()
			var task entity.OperatorTask
			err := db.WithContext(t.Context()).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, queued.Metadata.ID).Take(&task).Error
			if err != nil || !ok || time.Until(deadline) < modelconnection.RequestTimeout || task.LeaseUntil == nil || !task.LeaseUntil.After(deadline) || !task.Dispatched {
				t.Fatal("模型调用应拥有完整等待预算及覆盖结算的有效租约")
			}
			return exchange.response, exchange.err
		}
		priorCalls := calls
		logStart := logs.Len()
		runQueuedStep(t, ctx, tasks)
		response := annotationPoll(routes, clientOperators, publicToken, sopTask, queued.Metadata.ID)
		failure = taskReceipt(t, response, http.StatusOK, "FAILED")
		requireIdleQueue(t, ctx, tasks)
		if failure.Metadata.Code != exchange.code || failure.Data != nil || !strings.Contains(failure.Metadata.Message, exchange.hint) || calls != priorCalls+1 {
			t.Fatalf("未正确结算 %s，或重复派发", exchange.reason)
		}
		attemptLogs := logs.String()[logStart:]
		if !strings.Contains(attemptLogs, queued.Metadata.ID) || !strings.Contains(attemptLogs, exchange.reason) || !strings.Contains(attemptLogs, "duration_ms") || strings.Contains(attemptLogs, privateModelError) || strings.Contains(response.Body.String(), privateModelError) {
			t.Fatalf("阶段诊断缺失或泄露原始模型内容：%s", exchange.reason)
		}
		if strings.Contains(attemptLogs, "operator.upstream_response") != (exchange.response != nil) || strings.Contains(attemptLogs, "operator.upstream_body_received") != (exchange.code == "OPERATOR_OUTPUT_INVALID") {
			t.Fatalf("响应检查点与实际读取阶段不一致：%s", exchange.reason)
		}
	}
	replaceResponse = nil
	for _, rejection := range []struct {
		status int
		hint   string
		body   string
		reason string
	}{
		{http.StatusBadRequest, "支持视频输入", privateModelError, "upstream_rejected"},
		{http.StatusUnauthorized, "未接受当前 API Key", privateModelError, "upstream_rejected"},
		{http.StatusUnauthorized, "已禁用当前 API Key", `{"error":{"code":"auth_api_key_disabled","message":"` + privateModelError + `"}}`, "upstream_api_key_disabled"},
		{http.StatusForbidden, "有权调用所填模型", privateModelError, "upstream_rejected"},
		{http.StatusNotFound, "Base URL 和 model_name", privateModelError, "upstream_rejected"},
		{http.StatusUnsupportedMediaType, "短视频格式和大小", privateModelError, "upstream_rejected"},
		{http.StatusTooManyRequests, "检查配额", privateModelError, "upstream_rejected"},
	} {
		status = rejection.status
		rejectionBody = rejection.body
		priorCalls := calls
		logStart := logs.Len()
		key := fmt.Sprintf("model-rejection-%d-%s", status, rejection.reason)
		rejected := taskReceipt(t, submit(sopTask, clientOperators, key, sopInput, false), http.StatusAccepted, "PENDING")
		runQueuedStep(t, ctx, tasks)
		response := annotationPoll(routes, clientOperators, publicToken, sopTask, rejected.Metadata.ID)
		failure = taskReceipt(t, response, http.StatusOK, "FAILED")
		if rejection.reason == "upstream_api_key_disabled" {
			requireIdleQueue(t, ctx, tasks)
		}
		if failure.Metadata.Code != "OPERATOR_FAILED" || !strings.Contains(failure.Metadata.Message, fmt.Sprintf("HTTP %d", status)) || !strings.Contains(failure.Metadata.Message, rejection.hint) || calls != priorCalls+1 {
			t.Fatalf("模型明确拒绝时应给出状态和相应提示：HTTP %d", status)
		}
		if strings.Contains(response.Body.String(), privateModelError) || strings.Contains(logs.String(), privateModelError) || strings.Contains(response.Body.String(), "auth_api_key_disabled") {
			t.Fatal("上游拒绝正文不得进入回执或日志")
		}
		settlementLogs := logs.String()[logStart:]
		if !strings.Contains(settlementLogs, rejected.Metadata.ID) || !strings.Contains(settlementLogs, fmt.Sprintf(`"upstream_status":%d`, status)) || !strings.Contains(settlementLogs, fmt.Sprintf(`"reason":%q`, rejection.reason)) {
			t.Fatalf("上游拒绝缺少任务号、状态或故障分类：HTTP %d", status)
		}
	}
	priorCalls := calls
	queued := taskReceipt(t, submit(sopTask, clientOperators, "will-rotate", sopInput, false), http.StatusAccepted, "PENDING")
	if _, err := connections.Save(t.Context(), domain.WorkspaceID, modelconnection.Update{BaseURL: "https://model.example.test/v1", APIKey: "rotated-fixture-key"}); err != nil {
		t.Fatal(err)
	}
	runQueuedStep(t, ctx, tasks)
	failure = taskReceipt(t, annotationPoll(routes, clientOperators, publicToken, sopTask, queued.Metadata.ID), http.StatusOK, "FAILED")
	if failure.Metadata.Code != "NO_ALLOWED_ROUTE" || calls != priorCalls {
		t.Fatal("轮换连接后不得用新凭证继续旧任务")
	}
	for _, scenario := range caseTable {
		requireStatus(t, submit(scenario.id, clientOperators, "after-rotation-"+scenario.id, scenario.fields, false), http.StatusAccepted)
	}
}

// annotationPoll 按场景算子 ID 查询平台回执，不触发模型调用。
func annotationPoll(routes http.Handler, endpoint, token, id, taskID string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"operator_id":%q,"task_id":%q}`, id, taskID)
	return call(routes, http.MethodPost, endpoint+"/poll", token, consoleOrigin, "", body)
}

// mustJSONText 为替身模型装入合法的 JSON 字符串。
func mustJSONText(t *testing.T, value string) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
