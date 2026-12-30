// 本文件以真实路由和 PostgreSQL 验证部署者授权、失败重试和管理员唯一性。
package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

// TestAdminSetup 验证未启用时拒绝写入，迁移失败可恢复，成功后重建服务也不能重置账号。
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
	calls := 0
	// 将首次迁移失败限制在测试替身，第二次使用与迁移命令相同的持久化逻辑。
	migrate := func(ctx context.Context, input account.CreateInput) error {
		calls++
		if calls == 1 {
			return errors.New("private-setup-failure")
		}
		return accounts.Bootstrap(ctx, input)
	}
	// 每次重建服务以验证首次设置状态不依赖进程内标记。
	routes := func() http.Handler {
		service := account.NewSetupService(repository, auth.TokenDigest(code), migrate)
		return router.New(nil, "same-origin", router.Handlers{
			Setup:    handler.NewSetupHandler(service),
			Accounts: handler.NewAccountHandler(accounts),
		})
	}
	// 通过完整路由检查设置凭证的传输和日志边界。
	setup := func(input account.SetupInput, site string) *httptest.ResponseRecorder {
		encoded, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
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
		for _, sensitive := range []string{input.Password, input.Email, input.Code, "private-setup-failure"} {
			if strings.Contains(logs.String()+response.Body.String(), sensitive) {
				t.Fatal("设置响应或日志泄露了私有数据")
			}
		}
		if response.Header().Get("Set-Cookie") != "" || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("设置操作不能签发会话或缓存结果")
		}
		return response
	}
	invalid := payload
	invalid.Code = strings.Repeat("0", 32)
	requireStatus(t, setup(invalid, "same-origin"), http.StatusForbidden)
	requireStatus(t, setup(payload, "cross-site"), http.StatusForbidden)
	requireStatus(t, setup(payload, "same-origin"), http.StatusInternalServerError)
	requireStatus(t, setup(payload, "same-origin"), http.StatusNoContent)
	payload.Password = "must-not-overwrite-password"
	requireStatus(t, setup(payload, "same-origin"), http.StatusConflict)
	if calls != 2 {
		t.Fatal("无效或重放的请求不能触发迁移")
	}
	profile, _, err := accounts.Login(t.Context(), email, testPassword)
	if err != nil || profile.Role != account.PlatformAdmin {
		t.Fatal("首位管理员未正确保存")
	}
}
