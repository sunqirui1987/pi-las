// 本文件通过真实路由验证目录分页以及任务和账号表单的拒绝边界。
package router_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// TestOperatorPages 验证游标排除上一页末项，页大小受限。
func TestOperatorPages(t *testing.T) {
	routes := assembleTestRoutes(t, newMemberTestDatabase(t), nil)
	for _, size := range []string{"0", "101", "bad"} {
		response := call(routes, http.MethodGet, memberOperators+"?limit="+size, consoleToken, "", "", "")
		requireStatus(t, response, http.StatusBadRequest)
	}
	var cursor string
	for range 2 {
		path := memberOperators + "?limit=1&cursor=" + url.QueryEscape(cursor)
		response := call(routes, http.MethodGet, path, consoleToken, "", "", "")
		requireStatus(t, response, http.StatusOK)
		var page struct {
			Items []operator.TaskSummary `json:"items"`
			Next  string                 `json:"next_cursor"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Next != page.Items[0].ID || page.Next <= cursor {
			t.Fatal("分页重复或游标与末项不一致")
		}
		cursor = page.Next
	}
}

// TestInvalidSubmissions 确认不合规的请求不能进入幂等受理，也不能拿到会话。
func TestInvalidSubmissions(t *testing.T) {
	routes := assembleTestRoutes(t, newMemberTestDatabase(t), nil)
	const submit = clientOperators + "/submit"
	for _, tc := range []struct {
		path  string
		body  string
		field string
	}{
		{submit, `{}`, "data"},
		{submit, `{"data":"` + strings.Repeat("x", operator.MaxTaskData) + `"}`, "data"},
		{submit, `{"data":{},"confirm_external":true}`, "confirm_external"},
		{submit, `{"data":{},"unknown":true}`, "body"},
		{clientOperators + "/poll", `{}{}`, "body"},
		{loginPath, `{"password":"` + strings.Repeat("x", 4096) + `"}`, "body"},
		{"/internal/auth/invitations/accept", `[]`, "body"},
	} {
		response := call(routes, http.MethodPost, tc.path, publicToken, consoleOrigin, "invalid-form", tc.body)
		requireStatus(t, response, http.StatusBadRequest)
		var problem domain.Error
		if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		if problem.Field != tc.field || problem.Code != "INVALID_INPUT" || response.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s 未拒绝字段 %s", tc.path, tc.field)
		}
	}
}
