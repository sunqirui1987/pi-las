// 本文件回归客户运行 API 的现行协议。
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
	}
	if err := operator.Validate(operatorInput); err != nil {
		t.Fatalf("算子运行请求不符合协议：%v", err)
	}

	if err := operator.Validate(withField(operatorInput, "parameters", map[string]any{"fps": 4})); err != nil {
		t.Fatalf("算子应允许对象参数：%v", err)
	}

	for name, invalid := range map[string]struct {
		schemaInput map[string]any
		workflow    bool
	}{
		"工作流额外字段":      {withField(workflowInput, "scope", "write"), true},
		"算子参数不是对象":     {withField(operatorInput, "parameters", "wrong"), false},
		"算子携带工作流版本":    {withField(operatorInput, "workflow_version", 3), false},
		"工作流外发确认不是布尔值": {withField(workflowInput, "confirm_external", "true"), true},
		"算子外发确认不是布尔值":  {withField(operatorInput, "confirm_external", "true"), false},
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
		"run_id": "run_2", "operator_id": "las_embodied_caption", "operator_version": "v1",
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

// withField 浅复制对象后设置字段，防止非法样本互相污染。
func withField(source map[string]any, field string, value any) map[string]any {
	result := make(map[string]any, len(source)+1)
	for name, current := range source {
		result[name] = current
	}
	result[field] = value
	return result
}
