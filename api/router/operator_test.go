// 本文件核对算子目录只通过控制台登录态读取，客户 API 不再公开目录。
package router_test

import (
	"net/http"
	"testing"
)

// TestOperatorCatalogHTTP 验证旧客户目录已移除，当前目录由控制台会话读取且不泄露调用配置。
func TestOperatorCatalogHTTP(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)

	// 客户 Bearer 即使有效也不能读取已移除的目录及精确版本入口。
	requireStatus(t, call(routes, http.MethodGet, "/v1/operators", publicToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, "/v1/operators/test.alpha/versions/1", publicToken, "", "", ""), http.StatusNotFound)

	const catalogPath = "/internal/operators"
	requireStatus(t, accountCall(routes, http.MethodGet, catalogPath, nil, "", ""), http.StatusUnauthorized)

	listed := call(routes, http.MethodGet, catalogPath, consoleToken, "", "", "")
	requireStatus(t, listed, http.StatusOK)
	assertOperators(t, listed.Body.String(), []string{helloTask, objectTask, actionTask, sopTask}, []string{"base_url", "api_key"})
	for _, test := range []struct{ id, field string }{{objectTask, "view"}, {actionTask, "prompt_context"}, {sopTask, "candidates"}} {
		detail := call(routes, http.MethodGet, catalogPath+"/"+test.id, consoleToken, "", "", "")
		requireStatus(t, detail, http.StatusOK)
		assertOperators(t, detail.Body.String(), []string{test.id, test.field}, []string{"base_url", "api_key", "task_template"})
	}
}
