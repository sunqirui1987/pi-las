// 本文件回归客户运行 API 与普通 API 算子的同步文件协议。
package contracts

import (
	"encoding/json"
	"testing"

	spec "github.com/sunqirui1987/pi-las/prd"
)

const (
	workflowRuns = "/v1/workflows/{workflow_id}/runs"
	operatorRuns = "/v1/operators/{operator_id}/versions/{operator_version}/runs"
	runByID      = "/v1/runs/{run_id}"
)

// TestPublicContractContainsOnlyExecutionRoutes 固定客户 API 的三个运行入口及其方法。
func TestPublicContractContainsOnlyExecutionRoutes(t *testing.T) {
	document := decodeContract(t, spec.Public)
	paths := objectAt(t, document, "paths")
	want := map[string]string{
		workflowRuns: "post",
		operatorRuns: "post",
		runByID:      "get",
	}
	if len(paths) != len(want) {
		t.Fatalf("客户协议路径数=%d，期望=%d", len(paths), len(want))
	}
	for path, method := range want {
		item := objectAt(t, paths, path)
		if _, ok := item[method]; !ok {
			t.Fatalf("客户协议缺少 %s %s", method, path)
		}
		for field := range item {
			if field != method && field != "parameters" {
				t.Fatalf("客户协议在 %s 声明了额外操作 %s", path, field)
			}
		}
	}
}

// TestPublicRunRequestsMatchExecutionInput 核对两个提交入口只接收执行服务消费的字段。
func TestPublicRunRequestsMatchExecutionInput(t *testing.T) {
	workflow, err := PublicRequest(workflowRuns)
	if err != nil {
		t.Fatal(err)
	}
	workflowInput := map[string]any{
		"workflow_version":  3,
		"dataset_id":        "dataset_input",
		"target_dataset_id": "dataset_target",
		"confirm_external":  true,
	}
	if err := workflow.Validate(workflowInput); err != nil {
		t.Fatalf("工作流运行请求不符合协议：%v", err)
	}

	operator, err := PublicRequest(operatorRuns)
	if err != nil {
		t.Fatal(err)
	}
	operatorInput := map[string]any{
		"dataset_id":        "dataset_input",
		"target_dataset_id": "dataset_target",
		"confirm_external":  true,
	}
	if err := operator.Validate(operatorInput); err != nil {
		t.Fatalf("算子运行请求不符合协议：%v", err)
	}

	for name, invalid := range map[string]struct {
		schemaInput map[string]any
		workflow    bool
	}{
		"工作流额外字段":   {withField(workflowInput, "scope", "write"), true},
		"算子携带工作流版本": {withField(operatorInput, "workflow_version", 3), false},
		"工作流未确认外发":  {withField(workflowInput, "confirm_external", false), true},
		"算子未确认外发":   {withField(operatorInput, "confirm_external", false), false},
	} {
		schema := operator
		if invalid.workflow {
			schema = workflow
		}
		if err := schema.Validate(invalid.schemaInput); err == nil {
			t.Fatalf("协议接受了非法请求：%s", name)
		}
	}
}

// TestPublicRunResponsesMatchExecutionView 保证提交和查询共享当前执行投影且不泄漏内部字段。
func TestPublicRunResponsesMatchExecutionView(t *testing.T) {
	workflow := map[string]any{
		"run_id":           "run_1",
		"workflow_version": 3,
		"status":           "RUNNING",
		"snapshot_id":      "snapshot_input",
		"steps": []any{map[string]any{
			"node_id": "clean", "status": "RUNNING", "request_id": "run_1.clean.a1",
		}},
	}
	operator := map[string]any{
		"run_id": "run_2", "operator_id": "acme.clean", "operator_version": "1",
		"status": "SUCCEEDED", "snapshot_id": "snapshot_input",
		"steps": []any{map[string]any{
			"node_id": "operator", "status": "SUCCEEDED", "request_id": "run_2.operator.a1",
		}},
		"output": map[string]any{
			"dataset_id": "dataset_result", "snapshot_id": "snapshot_result",
			"format": "LEROBOT_V3", "episode_count": 4,
		},
	}
	checks := []struct {
		method string
		path   string
		status int
		value  map[string]any
	}{
		{"POST", workflowRuns, 202, workflow},
		{"POST", operatorRuns, 202, operator},
		{"GET", runByID, 200, operator},
	}
	for _, check := range checks {
		schema, err := PublicResponse(check.method, check.path, check.status)
		if err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(check.value); err != nil {
			t.Fatalf("%s %s 响应不符合协议：%v", check.method, check.path, err)
		}
	}

	run, err := PublicSchema("Run")
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Validate(withField(operator, "private_config", map[string]any{"url": "https://private.example"})); err == nil {
		t.Fatal("客户运行响应不得包含私有配置或地址")
	}
	both := withField(operator, "error", map[string]any{
		"code": "FAILED", "message": "失败", "request_id": "request_1", "retryable": false,
	})
	if err := run.Validate(both); err == nil {
		t.Fatal("客户运行响应不得同时包含 output 和 error")
	}
}

// TestOperatorServiceContainsOnlySynchronousInvoke 固定健康探测与同步调用入口并记录双重大小上限。
func TestOperatorServiceContainsOnlySynchronousInvoke(t *testing.T) {
	document := decodeContract(t, spec.Service)
	paths := objectAt(t, document, "paths")
	if len(paths) != 2 {
		t.Fatalf("算子服务协议路径数=%d，期望=2", len(paths))
	}
	health := objectAt(t, paths, "/healthz")
	if len(health) != 1 || health["get"] == nil {
		t.Fatal("算子服务必须只保留 GET /healthz 健康探测")
	}
	invoke := objectAt(t, paths, "/invoke")
	if len(invoke) != 1 || invoke["post"] == nil {
		t.Fatal("算子服务必须只保留 POST /invoke")
	}
	post := objectAt(t, invoke, "post")
	if post["x-pilas-max-bundle-bytes"] != float64(32<<20) {
		t.Fatal("算子服务协议必须声明 32 MiB 文件包上限")
	}
	if post["x-pilas-max-envelope-bytes"] != float64(48<<20) {
		t.Fatal("算子服务协议必须声明 48 MiB JSON 信封上限")
	}
	responses := objectAt(t, post, "responses")
	if len(responses) != 1 || responses["200"] == nil {
		t.Fatal("算子调用只允许同步 HTTP 200 响应")
	}
}

// TestOperatorServiceWireMatchesImplementation 验证内联文件线协议和示例，不接受地址、凭证或异步字段。
func TestOperatorServiceWireMatchesImplementation(t *testing.T) {
	invocation, err := ServiceSchema("Invocation")
	if err != nil {
		t.Fatal(err)
	}
	request := operatorInvocation()
	if err := invocation.Validate(request); err != nil {
		t.Fatalf("同步调用请求不符合协议：%v", err)
	}
	for name, invalid := range map[string]map[string]any{
		"旧版版本字段": withField(request, "version", "1"),
		"访问地址":   withField(request, "input", withField(objectAt(t, request, "input"), "url", "https://storage.example/file")),
		"凭证":     withField(request, "credential", "secret"),
		"异步回调":   withField(request, "callback_url", "https://operator.example/callback"),
	} {
		if err := invocation.Validate(invalid); err == nil {
			t.Fatalf("算子请求接受了%s", name)
		}
	}
	badBase64 := operatorInvocation()
	file := firstObject(t, objectAt(t, badBase64, "input"), "files")
	file["content"] = "not-base64!"
	if err := invocation.Validate(badBase64); err == nil {
		t.Fatal("算子请求不得接受非 Base64 文件正文")
	}

	result, err := ServiceSchema("InvocationResult")
	if err != nil {
		t.Fatal(err)
	}
	response := map[string]any{
		"request_id": "run_17.clean.part_01.a1",
		"output":     map[string]any{"files": []any{operatorFile()}},
	}
	if err := result.Validate(response); err != nil {
		t.Fatalf("同步调用响应不符合协议：%v", err)
	}
	if err := result.Validate(withField(response, "job_id", "job_1")); err == nil {
		t.Fatal("算子响应不得返回异步任务")
	}
}

// TestOperatorServiceExamplesMatchSchemas 保证文档中的线协议示例可由同一组件直接校验。
func TestOperatorServiceExamplesMatchSchemas(t *testing.T) {
	document := decodeContract(t, spec.Service)
	post := objectAt(t, objectAt(t, objectAt(t, document, "paths"), "/invoke"), "post")
	requestExample := objectAt(t, objectAt(t, objectAt(t, objectAt(t, post, "requestBody"), "content"), "application/json"), "example")
	requestSchema, err := ServiceSchema("Invocation")
	if err != nil {
		t.Fatal(err)
	}
	if err := requestSchema.Validate(requestExample); err != nil {
		t.Fatalf("算子请求示例不符合协议：%v", err)
	}
	response := objectAt(t, objectAt(t, post, "responses"), "200")
	responseExample := objectAt(t, objectAt(t, objectAt(t, response, "content"), "application/json"), "example")
	responseSchema, err := ServiceSchema("InvocationResult")
	if err != nil {
		t.Fatal(err)
	}
	if err := responseSchema.Validate(responseExample); err != nil {
		t.Fatalf("算子响应示例不符合协议：%v", err)
	}
}

// decodeContract 解码内嵌 OpenAPI 文档，失败时终止当前回归。
func decodeContract(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

// objectAt 读取对象字段，避免测试使用未经检查的类型断言。
func objectAt(t *testing.T, document map[string]any, field string) map[string]any {
	t.Helper()
	value, ok := document[field].(map[string]any)
	if !ok {
		t.Fatalf("字段 %s 必须是对象", field)
	}
	return value
}

// firstObject 读取对象数组中的首项并用给定名称报告边界错误。
func firstObject(t *testing.T, document map[string]any, field string) map[string]any {
	t.Helper()
	values, ok := document[field].([]any)
	if !ok || len(values) == 0 {
		t.Fatalf("字段 %s 必须是非空对象数组", field)
	}
	value, ok := values[0].(map[string]any)
	if !ok {
		t.Fatalf("字段 %s 的首项必须是对象", field)
	}
	return value
}

// withField 浅复制对象后设置字段，防止非法样本互相污染。
func withField(source map[string]any, field string, value any) map[string]any {
	result := make(map[string]any, len(source)+1)
	for name, current := range source {
		result[name] = current
	}
	result[field] = value
	return result
}

// operatorInvocation 构造与普通 API 算子实现一致的最小同步请求。
func operatorInvocation() map[string]any {
	return map[string]any{
		"request_id": "run_17.clean.part_01.a1", "operator_id": "acme.clean", "operator_version": "1",
		"input": map[string]any{
			"dataset_id": "dataset_raw_01", "snapshot_id": "snapshot_raw_17",
			"format": "LEROBOT_V3", "episode_count": 1, "files": []any{operatorFile()},
		},
	}
}

// operatorFile 构造一个带标准 Base64 正文的数据集相对文件。
func operatorFile() map[string]any {
	return map[string]any{"path": "meta/info.json", "content": "e30="}
}
