// 本文件通过真实路由和 PostgreSQL 验证模型配置回填、密钥隔离与恢复。
package router_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/account"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
)

// TestModelConnectionSettingsIsolation 验证只有管理员能读取密钥，以及故障后可重新配置。
func TestModelConnectionSettingsIsolation(t *testing.T) {
	routes, db, admin, first, _ := permissionsFixture(t)
	seedTokens(t, db)
	member := loginCookie(t, routes, first.Email, account.Member)
	var logs bytes.Buffer
	logger := logging.New(&logs)
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	const path = "/internal/admin/model-connection"
	const endpoint = "https://model.example.test/v1"
	const replacement = "fixture-model-replacement-key"
	read := func() *httptest.ResponseRecorder {
		return accountCall(logged, http.MethodGet, path, admin, "", "")
	}
	save := func(baseURL, key, model string) *httptest.ResponseRecorder {
		body := `{"base_url":"` + baseURL + `","api_key":"` + key + `","default_model":"` + model + `"}`
		return accountCall(logged, http.MethodPut, path, admin, consoleOrigin, body)
	}
	assertModelSettings(t, read(), "", "", "", false)
	assertModelSettings(t, save(endpoint, fixtureModelKey, "fixture-model"), endpoint, fixtureModelKey, "fixture-model", true)
	assertModelSettings(t, read(), endpoint, fixtureModelKey, "fixture-model", true)

	savedRow := func() entity.ModelConnection {
		t.Helper()
		var row entity.ModelConnection
		if err := db.WithContext(t.Context()).Where("workspace_id = ?", domain.WorkspaceID).Take(&row).Error; err != nil {
			t.Fatal("无法验证模型连接持久化")
		}
		return row
	}
	before := savedRow()
	assertModelSettings(t, save(endpoint+"/", "", "updated-model"), endpoint, fixtureModelKey, "updated-model", true)
	after := savedRow()
	if before.Revision != after.Revision || !bytes.Equal(before.Credentials, after.Credentials) || bytes.Contains(after.Credentials, []byte(fixtureModelKey)) {
		t.Fatal("仅更新模型偏好时必须保留加密凭证及连接修订")
	}
	requireStatus(t, save("https://other.example.test/v1", "", "updated-model"), http.StatusBadRequest)
	assertModelSettings(t, read(), endpoint, fixtureModelKey, "updated-model", true)

	memberRead := accountCall(logged, http.MethodGet, path, member, "", "")
	anonymousRead := accountCall(logged, http.MethodGet, path, nil, "", "")
	clientRead := call(logged, http.MethodGet, path, publicToken, "", "", "")
	requireStatus(t, memberRead, http.StatusForbidden)
	requireStatus(t, anonymousRead, http.StatusUnauthorized)
	requireStatus(t, clientRead, http.StatusUnauthorized)
	detail := accountCall(logged, http.MethodGet, memberOperators+"/"+actionTask, member, "", "")
	catalog := accountCall(logged, http.MethodGet, memberOperators, member, "", "")
	requireStatus(t, detail, http.StatusOK)
	requireStatus(t, catalog, http.StatusOK)
	for _, response := range []*httptest.ResponseRecorder{memberRead, anonymousRead, clientRead, detail, catalog} {
		if strings.Contains(response.Body.String(), fixtureModelKey) || strings.Contains(response.Body.String(), `"api_key"`) {
			t.Fatal("非管理员配置响应不得包含模型密钥")
		}
	}

	// 模拟无法解密的旧凭证，验证管理员仍可补填新密钥。
	if err := db.WithContext(t.Context()).Model(&entity.ModelConnection{}).
		Where("workspace_id = ?", domain.WorkspaceID).
		Update("credentials", []byte("unreadable-fixture")).Error; err != nil {
		t.Fatal("无法构造凭证损坏夹具")
	}
	unreadable := read()
	assertModelSettings(t, unreadable, endpoint, "", "updated-model", false)
	requestID := unreadable.Header().Get(handler.RequestIDHeader)
	if requestID == "" || !strings.Contains(logs.String(), `"request_id":"`+requestID+`"`) || !strings.Contains(logs.String(), "credentials_unreadable") {
		t.Fatal("解密故障须按请求编号留下安全原因")
	}
	assertModelSettings(t, save(endpoint, replacement, "updated-model"), endpoint, replacement, "updated-model", true)
	assertModelSettings(t, read(), endpoint, replacement, "updated-model", true)
	if savedRow().Revision == before.Revision {
		t.Fatal("替换凭证须轮换连接修订")
	}
	for _, secret := range []string{fixtureModelKey, replacement, endpoint} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("配置日志不得记录模型地址或密钥")
		}
	}
}

// assertModelSettings 检查管理员回填值与响应保护，断言失败时不显示密钥。
func assertModelSettings(t *testing.T, response *httptest.ResponseRecorder, baseURL, key, model string, configured bool) {
	t.Helper()
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatal("管理员配置响应须成功、禁止缓存且仅供同源使用")
	}
	var result struct {
		BaseURL      string `json:"base_url"`
		APIKey       string `json:"api_key"`
		DefaultModel string `json:"default_model"`
		Configured   bool   `json:"configured"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.BaseURL != baseURL || result.APIKey != key || result.DefaultModel != model || result.Configured != configured {
		t.Fatal("管理员未收到预期的模型配置")
	}
}
