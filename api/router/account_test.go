// 账号测试验证共享会话与两类控制台路由的角色隔离。
package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

const (
	loginPath          = "/internal/auth/login"
	currentPath        = "/internal/auth/me"
	logoutPath         = "/internal/auth/logout"
	workspaceOperators = "/internal/operators/submit"
	usersPath          = "/internal/admin/users"
	otherOrigin        = "https://other.example.test"
	testPassword       = "only for account integration tests"
)

// TestAccountHTTP 验证空库初始化、单会话、角色隔离与停用撤销。
func TestAccountHTTP(t *testing.T) {
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	routes := assembleTestRoutes(t, db, nil)
	accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
	input := account.CreateInput{Name: "平台管理员", Email: "admin@example.test", Password: testPassword}
	results := make(chan error, 2)
	for range cap(results) {
		go func() {
			results <- accounts.Bootstrap(t.Context(), input)
		}()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	replacement := input
	replacement.Password = "replacement must not work"
	if err := accounts.Bootstrap(t.Context(), replacement); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, accountCall(routes, "POST", loginPath, nil, consoleOrigin, loginInput(input.Email, replacement.Password)), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", loginPath, nil, otherOrigin, loginInput(input.Email, testPassword)), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "GET", usersPath, nil, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", "/admin/auth/login", nil, consoleOrigin, "{}"), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", "/admin/projects", nil, "", ""), http.StatusNotFound)
	old := loginCookie(t, routes, input.Email, account.PlatformAdmin)
	current := loginCookie(t, routes, input.Email, account.PlatformAdmin)
	requireStatus(t, accountCall(routes, "GET", currentPath, old, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", logoutPath, old, consoleOrigin, ""), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "GET", currentPath, current, "", ""), http.StatusOK)
	requireStatus(t, accountCall(routes, "POST", workspaceOperators, current, otherOrigin, "{}"), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "POST", logoutPath, current, otherOrigin, ""), http.StatusForbidden)
	users := "/internal/admin/users"
	listed := accountCall(routes, "GET", users, current, "", "")
	requireStatus(t, listed, http.StatusOK)
	var profiles []account.Profile
	if err := json.Unmarshal(listed.Body.Bytes(), &profiles); err != nil || len(profiles) != 1 || profiles[0].Email != input.Email {
		t.Fatal("平台管理员没有出现在用户列表")
	}
	member := addTestUser(t, routes, current, "member@example.test")
	memberCookie := loginCookie(t, routes, member.Email, account.Member)
	requireStatus(t, accountCall(routes, "GET", usersPath, memberCookie, "", ""), http.StatusForbidden)
	const tokensPath = "/internal/tokens"
	const tokenInput = `{"name":"CI"}`
	requireStatus(t, accountCall(routes, "POST", tokensPath, memberCookie, otherOrigin, tokenInput), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "POST", tokensPath, nil, consoleOrigin, tokenInput), http.StatusUnauthorized)
	issued := accountCall(routes, "POST", tokensPath, current, consoleOrigin, tokenInput)
	requireStatus(t, issued, http.StatusCreated)
	var token admin.IssuedToken
	if err := json.Unmarshal(issued.Body.Bytes(), &token); err != nil || token.Secret == "" {
		t.Fatal("令牌创建响应缺少明文")
	}
	tokens := accountCall(routes, "GET", tokensPath, memberCookie, "", "")
	requireStatus(t, tokens, http.StatusOK)
	if strings.Contains(tokens.Body.String(), token.Secret) {
		t.Fatal("列表返回了明文令牌")
	}
	// 密钥展示仅在独立同源接口可用，重新装配后仍能解密。
	routes = assembleTestRoutes(t, db, nil)
	display := tokensPath + "/display"
	requireStatus(t, accountCall(routes, "POST", display, current, otherOrigin, ""), 403)
	requireStatus(t, call(routes, "POST", display, token.Secret, consoleOrigin, "", ""), 401)
	visible := accountCall(routes, "POST", display, current, consoleOrigin, "")
	requireStatus(t, visible, 200)
	if visible.Header().Get("Cache-Control") != "no-store" || !strings.Contains(visible.Body.String(), token.Secret) {
		t.Fatal("管理员无法安全回看 Key")
	}
	hidden := accountCall(routes, "POST", display, memberCookie, consoleOrigin, "")
	requireStatus(t, hidden, 200)
	if strings.Contains(hidden.Body.String(), token.Secret) || !strings.Contains(hidden.Body.String(), `"state":"private"`) {
		t.Fatal("普通成员可读取其他成员的 Key")
	}
	seedTokens(t, db)
	restore := "/internal/admin/tokens/client/secret"
	body := `{"secret":"` + publicToken + `"}`
	requireStatus(t, accountCall(routes, "PUT", restore, memberCookie, consoleOrigin, body), 403)
	requireStatus(t, accountCall(routes, "PUT", restore, current, otherOrigin, body), 403)
	requireStatus(t, accountCall(routes, "PUT", restore, current, consoleOrigin, `{"secret":"`+otherToken+`"}`), 400)
	requireStatus(t, accountCall(routes, "PUT", restore, current, consoleOrigin, body), 204)
	requireStatus(t, accountCall(routes, "PUT", restore, current, consoleOrigin, body), 400)
	recovered := accountCall(routes, "POST", display, current, consoleOrigin, "")
	if !strings.Contains(recovered.Body.String(), publicToken) || strings.Contains(recovered.Body.String(), otherToken) {
		t.Fatal("补存原值后展示范围不正确")
	}
	single := tokensPath + "/" + token.ID + "/display"
	requireStatus(t, accountCall(routes, "POST", single, current, otherOrigin, ""), 403)
	requireStatus(t, call(routes, "POST", single, token.Secret, consoleOrigin, "", ""), 401)
	selected := accountCall(routes, "POST", single, current, consoleOrigin, "")
	items := workflowResponse[[]admin.DisplayToken](t, selected, 200)
	if len(items) != 1 || items[0].Secret != token.Secret || selected.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("单条查询必须只展示目标 Key 并禁止缓存")
	}
	private := accountCall(routes, "POST", single, memberCookie, consoleOrigin, "")
	items = workflowResponse[[]admin.DisplayToken](t, private, 200)
	if len(items) != 1 || items[0].State != "private" || items[0].Secret != "" {
		t.Fatal("单条查询不得泄露他人 Key")
	}
	const missingTask = "task_missing"
	requireStatus(t, pollOperator(routes, clientOperators, token.Secret, greetingTask, missingTask), http.StatusNotFound)
	revokePath := "/internal/admin/tokens/" + token.ID
	requireStatus(t, accountCall(routes, "DELETE", revokePath, memberCookie, consoleOrigin, ""), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "PATCH", usersPath+"/"+member.ID, current, consoleOrigin, `{"disabled":true}`), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "GET", currentPath, memberCookie, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "GET", tokensPath, memberCookie, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", tokensPath, memberCookie, consoleOrigin, tokenInput), http.StatusUnauthorized)
	requireStatus(t, pollOperator(routes, clientOperators, token.Secret, greetingTask, missingTask), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "DELETE", revokePath, current, consoleOrigin, ""), http.StatusNoContent)
	requireStatus(t, pollOperator(routes, clientOperators, token.Secret, greetingTask, missingTask), http.StatusUnauthorized)
	if strings.Contains(accountCall(routes, "POST", display, current, consoleOrigin, "").Body.String(), token.Secret) {
		t.Fatal("已撤销凭证仍可读取")
	}
	requireStatus(t, accountCall(routes, "POST", logoutPath, current, consoleOrigin, ""), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "GET", currentPath, current, "", ""), http.StatusUnauthorized)
}

// loginInput 编码测试邮箱与密码，不将明文输出至失败报告。
func loginInput(email, password string) string {
	encoded, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		panic("无法编码测试登录表单")
	}
	return string(encoded)
}

// loginCookie 通过真实登录获取带安全属性的 Cookie，并检查响应体不含令牌。
func loginCookie(t *testing.T, routes http.Handler, email, role string) *http.Cookie {
	t.Helper()
	response := accountCall(routes, "POST", loginPath, nil, consoleOrigin, loginInput(email, testPassword))
	requireStatus(t, response, http.StatusOK)
	var profile account.Profile
	if err := json.Unmarshal(response.Body.Bytes(), &profile); err != nil || profile.Role != role {
		t.Fatal("登录响应角色不符合预期")
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("登录应签发单个 Cookie")
	}
	cookie := cookies[0]
	if cookie.Name != auth.SessionCookie || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode ||
		cookie.Domain != "" || cookie.Path != "/internal" || cookie.MaxAge != int(account.SessionLifetime.Seconds()) ||
		cookie.Value == "" || strings.Contains(response.Body.String(), cookie.Value) {
		t.Fatal("会话 Cookie 的作用域、属性或响应暴露不符合约定")
	}
	return cookie
}

// accountCall 用真实 Cookie 请求测试路由，显式控制原点。
func accountCall(routes http.Handler, method, path string, cookie *http.Cookie, origin, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	return response
}
