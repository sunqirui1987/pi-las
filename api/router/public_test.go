// 本文件验证客户算子入口随处理器注册，且旧执行路径已移除。
package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sunqirui1987/pi-las/api/handler"
)

// TestClientOperatorRoutes 验证客户 Submit 和 Poll 使用当前协议路径。
func TestClientOperatorRoutes(t *testing.T) {
	mux := http.NewServeMux()
	registerPublic(mux, nil, Handlers{OperatorTasks: &handler.OperatorTaskHandler{}})
	for _, path := range []string{"/v1/operators/submit", "/v1/operators/poll"} {
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, path, nil))
		if pattern != "POST "+path {
			t.Errorf("%s 匹配到 %q", path, pattern)
		}
	}
	_, old := mux.Handler(httptest.NewRequest(http.MethodPost, "/v1/operators/hello_world/versions/v1/runs", nil))
	if old != "" {
		t.Errorf("仍注册旧算子路径：%s", old)
	}
}
