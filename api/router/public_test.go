// 本文件核对客户 OpenAPI 的三个运行操作确实由现行网关路由注册。
package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/handler"
	spec "github.com/sunqirui1987/pi-las/prd"
)

// TestPublicContractRoutesMatchMux 用实际路由表拦住协议与生产注册不一致的客户操作。
func TestPublicContractRoutesMatchMux(t *testing.T) {
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(spec.Public, &document); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"POST /v1/workflows/{workflow_id}/runs":                             "/v1/workflows/workflow_1/runs",
		"POST /v1/operators/{operator_id}/versions/{operator_version}/runs": "/v1/operators/operator_1/versions/1/runs",
		"GET /v1/runs/{run_id}":                                             "/v1/runs/run_1",
	}
	declared := make(map[string]bool, len(want))
	for path, item := range document.Paths {
		for operation := range item {
			if !httpOperation(operation) {
				continue
			}
			declared[strings.ToUpper(operation)+" "+path] = true
		}
	}
	if len(declared) != len(want) {
		t.Fatalf("客户协议操作数=%d，期望=%d：%v", len(declared), len(want), declared)
	}
	mux := http.NewServeMux()
	registerPublic(mux, nil, Handlers{Runs: &handler.ExecutionHandler{}})
	for expected, requestPath := range want {
		if !declared[expected] {
			t.Fatalf("客户协议缺少 %s", expected)
		}
		method := strings.SplitN(expected, " ", 2)[0]
		// 只匹配请求而不调用业务 Handler，无需数据库或令牌。
		_, actual := mux.Handler(httptest.NewRequest(method, requestPath, nil))
		if actual != expected {
			t.Errorf("客户协议声明 %q，网关匹配 %q", expected, actual)
		}
	}
}

// httpOperation 识别 OpenAPI Path Item 中可执行的 HTTP 方法。
func httpOperation(operation string) bool {
	switch operation {
	case "get", "post", "put", "patch", "delete", "head", "options", "trace":
		return true
	default:
		return false
	}
}
