// 账号测试验证共享会话与两类控制台路由的角色隔离。
package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// TestAccountHTTP 验证空库初始化、多端登录、角色隔离与停用撤销。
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
	requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(input.Email, replacement.Password)), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", loginPath, "", otherOrigin, loginInput(input.Email, testPassword)), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "GET", usersPath, "", "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", "/admin/auth/login", "", consoleOrigin, "{}"), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", "/admin/projects", "", "", ""), http.StatusNotFound)
	old := loginKey(t, routes, input.Email, account.PlatformAdmin)
	current := loginKey(t, routes, input.Email, account.PlatformAdmin)
	requireStatus(t, accountCall(routes, "GET", currentPath, old, "", ""), http.StatusOK)
	if old == current {
		t.Fatal("不同登录必须使用不同的 AuthKey")
	}
	requireStatus(t, accountCall(routes, "POST", logoutPath, old, consoleOrigin, ""), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "GET", currentPath, old, "", ""), http.StatusUnauthorized)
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
	memberKey := loginKey(t, routes, member.Email, account.Member)
	requireStatus(t, accountCall(routes, "GET", usersPath, memberKey, "", ""), http.StatusForbidden)
	const tokensPath = "/internal/tokens"
	const tokenInput = `{"name":"CI"}`
	requireStatus(t, accountCall(routes, "POST", tokensPath, memberKey, otherOrigin, tokenInput), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "POST", tokensPath, "", consoleOrigin, tokenInput), http.StatusUnauthorized)
	issued := accountCall(routes, "POST", tokensPath, current, consoleOrigin, tokenInput)
	requireStatus(t, issued, http.StatusCreated)
	var token admin.IssuedToken
	if err := json.Unmarshal(issued.Body.Bytes(), &token); err != nil || token.Secret == "" {
		t.Fatal("令牌创建响应缺少明文")
	}
	tokens := accountCall(routes, "GET", tokensPath, memberKey, "", "")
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
	hidden := accountCall(routes, "POST", display, memberKey, consoleOrigin, "")
	requireStatus(t, hidden, 200)
	if strings.Contains(hidden.Body.String(), token.Secret) || !strings.Contains(hidden.Body.String(), `"state":"private"`) {
		t.Fatal("普通成员可读取其他成员的 Key")
	}
	if token.ExpiresAt.Before(time.Now()) {
		t.Fatal("客户 JWT 缺少到期时间")
	}
	single := tokensPath + "/" + token.ID + "/display"
	requireStatus(t, accountCall(routes, "POST", single, current, otherOrigin, ""), 403)
	requireStatus(t, call(routes, "POST", single, token.Secret, consoleOrigin, "", ""), 401)
	selected := accountCall(routes, "POST", single, current, consoleOrigin, "")
	items := workflowResponse[[]admin.DisplayToken](t, selected, 200)
	if len(items) != 1 || items[0].Secret != token.Secret || selected.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("单条查询必须只展示目标 Key 并禁止缓存")
	}
	private := accountCall(routes, "POST", single, memberKey, consoleOrigin, "")
	items = workflowResponse[[]admin.DisplayToken](t, private, 200)
	if len(items) != 1 || items[0].State != "private" || items[0].Secret != "" {
		t.Fatal("单条查询不得泄露他人 Key")
	}
	const missingTask = "task_missing"
	requireStatus(t, pollOperator(routes, clientOperators, token.Secret, greetingTask, missingTask), http.StatusNotFound)
	revokePath := "/internal/admin/tokens/" + token.ID
	requireStatus(t, accountCall(routes, "DELETE", revokePath, memberKey, consoleOrigin, ""), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "PATCH", usersPath+"/"+member.ID, current, consoleOrigin, `{"disabled":true}`), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "GET", currentPath, memberKey, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "GET", tokensPath, memberKey, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", tokensPath, memberKey, consoleOrigin, tokenInput), http.StatusUnauthorized)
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

// loginKey 核对原值仅在登录响应中返回。
func loginKey(t *testing.T, routes http.Handler, email, role string) string {
	t.Helper()
	response := accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(email, testPassword))
	requireStatus(t, response, http.StatusOK)
	var result struct {
		account.Profile
		account.LoginKey
	}
	if json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Role != role || strings.Count(result.Key, ".") != 2 ||
		result.ExpiresAt.IsZero() || response.Header().Get("Set-Cookie") != "" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("登录响应缺少账号、独立 AuthKey、过期时间或缓存保护")
	}
	return result.Key
}

// accountCall 通过 Authorization 请求控制台。
func accountCall(routes http.Handler, method, path string, authKey string, origin, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	if authKey != "" {
		request.Header.Set("Authorization", "Bearer "+authKey)
	}
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	return response
}

// TestJWTIsolation 覆盖浏览器旧认证、数据库提前失效、客户凭证回查和后台授权。
func TestJWTIsolation(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)
	for _, header := range []string{"Cookie", "Authorization"} {
		req := httptest.NewRequest("GET", currentPath, nil)
		if header == "Cookie" {
			req.AddCookie(&http.Cookie{Name: "pilas_session", Value: consoleToken})
		} else {
			req.Header.Add(header, "Bearer "+consoleToken)
			req.Header.Add(header, "Bearer "+consoleToken)
		}
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		requireStatus(t, res, http.StatusUnauthorized)
	}
	requireStatus(t, accountCall(routes, "GET", currentPath, publicToken, "", ""), 401)
	requireStatus(t, accountCall(routes, "GET", currentPath, consoleToken+"x", "", ""), 401)
	if err := db.Exec("UPDATE pilas_client_tokens SET expires_at=now()-interval '1 minute' WHERE id='client'").Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, pollOperator(routes, clientOperators, publicToken, greetingTask, "missing"), 401)
	repository := store.NewClientTokenRepository(store.NewDatabase(db))
	if _, err := repository.ResolveToken(t.Context(), "client", "workspace"); err == nil {
		t.Fatal("后台仍可使用到期凭证")
	}
	for _, test := range []struct{ method, path string }{{"GET", "/internal/tokens"}, {"POST", "/internal/tokens/client/display"}} {
		res := accountCall(routes, test.method, test.path, consoleToken, consoleOrigin, "")
		requireStatus(t, res, 200)
		if strings.TrimSpace(res.Body.String()) != "[]" {
			t.Fatal("到期程序凭证仍可见")
		}
	}
	if err := db.Exec("UPDATE pilas_auth_keys SET expires_at=now()-interval '1 minute'").Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, accountCall(routes, "GET", currentPath, consoleToken, "", ""), 401)
}
