// 本文件用真实控制台路由验证添加用户、改密授权和密码轮换后的会话隔离。
package router_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
)

const passwordPath = "/internal/auth/password"

// TestCreateUsers 验证角色由管理员明确指定，邮箱冲突不会覆盖原账号。
func TestCreateUsers(t *testing.T) {
	routes, _, manager, first, _ := permissionsFixture(t)
	const body = `{"name":"新管理员","email":"Next@example.test","password":"` + testPassword + `","role":"platform_admin"}`
	for _, path := range []string{"/internal/admin/invitations", "/internal/auth/invitations/accept"} {
		requireStatus(t, accountCall(routes, "POST", path, manager, consoleOrigin, "{}"), http.StatusNotFound)
	}
	for _, invalid := range []string{
		strings.Replace(body, "platform_admin", "owner", 1),
		strings.Replace(body, `,"role":"platform_admin"`, "", 1),
		strings.Replace(body, testPassword, `bad\ntext`, 1),
		strings.Replace(body, testPassword, "", 1),
		strings.Replace(body, testPassword, strings.Repeat(" ", 12), 1),
		strings.Replace(body, "Next@example.test", "invalid", 1),
		strings.Replace(body, "新管理员", " ", 1),
	} {
		requireStatus(t, accountCall(routes, "POST", usersPath, manager, consoleOrigin, invalid), http.StatusBadRequest)
	}
	member := loginKey(t, routes, first.Email, account.Member)
	requireStatus(t, accountCall(routes, "POST", usersPath, member, consoleOrigin, body), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "POST", usersPath, manager, otherOrigin, body), http.StatusForbidden)
	created := accountCall(routes, "POST", usersPath, manager, consoleOrigin, body)
	requireStatus(t, created, http.StatusCreated)
	var user account.Profile
	if err := json.Unmarshal(created.Body.Bytes(), &user); err != nil || user.Email != "next@example.test" || user.Role != account.PlatformAdmin {
		t.Fatal("管理员角色或邮箱未正确保存")
	}
	duplicate := strings.NewReplacer("Next@", "next@", "platform_admin", "user", testPassword, "another-password").Replace(body)
	requireStatus(t, accountCall(routes, "POST", usersPath, manager, consoleOrigin, duplicate), http.StatusConflict)
	another := loginKey(t, routes, user.Email, account.PlatformAdmin)
	requireStatus(t, accountCall(routes, "GET", usersPath, another, "", ""), http.StatusOK)
	path := usersPath + "/" + user.ID
	requireStatus(t, accountCall(routes, "PATCH", path, manager, consoleOrigin, `{"disabled":true}`), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "PUT", path+"/password", manager, consoleOrigin, `{"password":"another-password"}`), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", currentPath, another, "", ""), http.StatusOK)
}

// TestChangePassword 验证两种角色均需本人密码，改密失败保留会话，成功后立即失效。
func TestChangePassword(t *testing.T) {
	routes, _, manager, first, _ := permissionsFixture(t)
	member := loginKey(t, routes, first.Email, account.Member)
	otherLogin := loginKey(t, routes, first.Email, account.Member)
	const replacement = "短"
	const body = `{"current_password":"` + testPassword + `","password":"` + replacement + `"}`
	requireStatus(t, accountCall(routes, "PUT", passwordPath, "", consoleOrigin, body), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "PUT", passwordPath, member, otherOrigin, body), http.StatusForbidden)
	for _, invalid := range []string{
		strings.Replace(body, testPassword, "wrong", 1),
		strings.Replace(body, replacement, testPassword, 1),
		strings.Replace(body, replacement, " ", 1),
		strings.Replace(body, "{", `{"user_id":"other",`, 1),
	} {
		requireStatus(t, accountCall(routes, "PUT", passwordPath, member, consoleOrigin, invalid), http.StatusBadRequest)
	}
	for email, authKey := range map[string]string{first.Email: member, "platform@example.test": manager} {
		requireStatus(t, accountCall(routes, "GET", currentPath, authKey, "", ""), http.StatusOK)
		changed := accountCall(routes, "PUT", passwordPath, authKey, consoleOrigin, body)
		requireStatus(t, changed, http.StatusNoContent)
		if changed.Header().Get("Set-Cookie") != "" || changed.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("本人改密不应设置 Cookie 或允许缓存")
		}
		requireStatus(t, accountCall(routes, "GET", currentPath, authKey, "", ""), http.StatusUnauthorized)
		requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(email, testPassword)), http.StatusUnauthorized)
		requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(email, replacement)), http.StatusOK)
	}
	requireStatus(t, accountCall(routes, "GET", currentPath, otherLogin, "", ""), http.StatusUnauthorized)
}

// TestLongPassword 验证超过 bcrypt 上限的尾部参与登录和改密，失败不撤销原会话。
func TestLongPassword(t *testing.T) {
	routes, _, manager, first, _ := permissionsFixture(t)
	prefix := strings.Repeat("密", 24)
	password := prefix + "甲"
	path := usersPath + "/" + first.ID + "/password"
	reset := `{"password":"` + password + `"}`
	requireStatus(t, accountCall(routes, "PUT", path, manager, consoleOrigin, reset), http.StatusNoContent)
	for _, wrong := range []string{prefix, prefix + "乙"} {
		requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(first.Email, wrong)), http.StatusUnauthorized)
	}
	login := accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(first.Email, password))
	requireStatus(t, login, http.StatusOK)
	member := workflowResponse[account.LoginKey](t, login, 200).Key
	body := `{"current_password":"` + password + `","password":"x"}`
	wrong := strings.Replace(body, "甲", "乙", 1)
	rejected := accountCall(routes, "PUT", passwordPath, member, consoleOrigin, wrong)
	requireStatus(t, rejected, http.StatusBadRequest)
	if !strings.Contains(rejected.Body.String(), "当前密码不正确") || strings.Contains(rejected.Body.String(), prefix) {
		t.Fatal("当前密码错误应明确提示且不得回显输入")
	}
	requireStatus(t, accountCall(routes, "PUT", passwordPath, member, consoleOrigin, body), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(first.Email, "x")), http.StatusOK)
}

// TestMemberPasswordReset 验证管理员改密与旧密码登录交错时不会重新签发过期会话。
func TestMemberPasswordReset(t *testing.T) {
	routes, db, manager, first, _ := permissionsFixture(t)
	member := loginKey(t, routes, first.Email, account.Member)
	repo := store.NewAccountRepository(store.NewDatabase(db))
	before, err := repo.UserByEmail(t.Context(), first.Email)
	if err != nil {
		t.Fatal(err)
	}
	path := usersPath + "/" + first.ID
	const password = "replacement-test-value"
	const body = `{"password":"` + password + `"}`
	requireStatus(t, accountCall(routes, "PUT", path+"/password", member, consoleOrigin, body), http.StatusForbidden)
	var output bytes.Buffer
	logger := logging.New(&output)
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	changed := accountCall(logged, "PUT", path+"/password", manager, consoleOrigin, body)
	requireStatus(t, changed, http.StatusNoContent)
	requestID := changed.Header().Get(handler.RequestIDHeader)
	logs := output.String()
	if requestID == "" || !strings.Contains(logs, requestID) || !strings.Contains(logs, "actor_id") ||
		!strings.Contains(logs, "PUT /internal/admin/users/{user}/password") || !strings.Contains(logs, `"status":204`) {
		t.Fatal("缺少改密请求编号、操作人或结算信息")
	}
	for _, secret := range []string{manager, member, password, first.Email, testPassword} {
		if strings.Contains(logs, secret) {
			t.Fatal("改密日志包含敏感信息")
		}
	}
	// 模拟登录已通过旧密码比较，但直到改密提交后才发放会话。
	err = repo.IssueSession(t.Context(), first.ID, before.PasswordHash, auth.TokenDigest("stale"), time.Now().Add(time.Hour))
	if !errors.Is(err, account.ErrMissing) {
		t.Fatal("旧摘要不能在改密提交后发放会话")
	}
	requireStatus(t, accountCall(routes, "GET", currentPath, member, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "GET", currentPath, manager, "", ""), http.StatusOK)
	requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(first.Email, testPassword)), http.StatusUnauthorized)
	requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(first.Email, password)), http.StatusOK)
	requireStatus(t, accountCall(routes, "PATCH", path, manager, consoleOrigin, `{"disabled":true}`), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "PUT", path+"/password", manager, consoleOrigin, body), http.StatusNoContent)
	requireStatus(t, accountCall(routes, "POST", loginPath, "", consoleOrigin, loginInput(first.Email, password)), http.StatusUnauthorized)
}
