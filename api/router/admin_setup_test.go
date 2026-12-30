// 本文件以真实路由和 PostgreSQL 验证部署者授权、失败重试和首位管理员只能初始化一次。
package router_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/router"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
)

// TestAdminSetup 验证未启用时拒绝写入，输入错误可重试，成功后重建服务也不能重置账号。
func TestAdminSetup(t *testing.T) {
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	repository := store.NewAccountRepository(store.NewDatabase(db))
	accounts := account.NewAccountService(repository)
	const path = "/internal/auth/setup"
	const code = "1234567890abcdef1234567890abcdef"
	const email = "first@example.test"
	payload := account.SetupInput{Code: code, Email: email, Password: testPassword}
	disabled := router.New(nil, "same-origin", router.Handlers{})
	requireStatus(t, accountCall(disabled, "POST", path, nil, consoleOrigin, "{}"), http.StatusMethodNotAllowed)
	// 每次重建服务以验证首次设置状态不依赖进程内标记。
	routes := func() http.Handler {
		service := account.NewSetupService(account.NewAccountService(repository), auth.TokenDigest(code))
		return router.New(nil, "same-origin", router.Handlers{
			Setup:    handler.NewSetupHandler(service),
			Accounts: handler.NewAccountHandler(accounts),
		})
	}
	// 通过完整路由检查设置凭证的传输和日志边界。
	setup := func(input account.SetupInput, site string) *httptest.ResponseRecorder {
		encoded, err := json.Marshal(input)
		if err != nil {
			t.Error(err)
		}
		var logs bytes.Buffer
		ctx := logging.WithLogger(t.Context(), logging.New(&logs))
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", consoleOrigin)
		req.Header.Set("X-Forwarded-Host", "console.example.test")
		req.Header.Set("Sec-Fetch-Site", site)
		response := httptest.NewRecorder()
		routes().ServeHTTP(response, req)
		for _, sensitive := range []string{input.Password, input.Email, input.Code} {
			if strings.Contains(logs.String()+response.Body.String(), sensitive) {
				t.Error("设置响应或日志泄露了私有数据")
			}
		}
		if response.Header().Get("Set-Cookie") != "" || response.Header().Get("Cache-Control") != "no-store" {
			t.Error("设置操作不能签发会话或缓存结果")
		}
		return response
	}
	invalid := payload
	invalid.Code = strings.Repeat("0", 32)
	requireStatus(t, setup(invalid, "same-origin"), http.StatusForbidden)
	requireStatus(t, setup(payload, "cross-site"), http.StatusForbidden)
	invalid = payload
	invalid.Password = strings.Repeat(" ", 12)
	requireStatus(t, setup(invalid, "same-origin"), http.StatusBadRequest)
	// 两套独立的路由和账号服务同时提交，只有数据库可以裁决胜者。
	results := make(chan int, 2)
	for _, address := range []string{email, "second@example.test"} {
		candidate := payload
		candidate.Email = address
		go func() {
			results <- setup(candidate, "same-origin").Code
		}()
	}
	counts := map[int]int{}
	for range 2 {
		counts[<-results]++
	}
	if counts[http.StatusNoContent] != 1 || counts[http.StatusConflict] != 1 {
		t.Fatalf("并发设置结果错误 %v", counts)
	}
	payload.Password = "must-not-overwrite-password"
	requireStatus(t, setup(payload, "same-origin"), http.StatusConflict)
	users, err := repository.ListUsers(t.Context())
	if err != nil || len(users) != 1 {
		t.Fatal("并发初始化只能写入一个账号")
	}
	profile, _, err := accounts.Login(t.Context(), users[0].Email, testPassword)
	if err != nil || profile.Role != account.PlatformAdmin {
		t.Fatal("首位管理员未正确保存")
	}
}
