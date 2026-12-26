// 算子登记与工作流版本的跨层测试，使用隔离 PostgreSQL，不实际调用模型。
package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// registrationBody 提供一个从图像帧生成标签的后台表单，不发起外部调用。
const registrationBody = `{"operator_id":"test.model","version":"1","name":"图像打标","input_type":"pi.lerobot.frames@1","output_type":"pi.lerobot.labels@1","config":{"kind":"MODEL"}}`

// TestOperatorRegistration 验证后台发布权限、幂等和直连模型禁用。
func TestOperatorRegistration(t *testing.T) {
	routes, db, platform, first, second := permissionsFixture(t)
	member := loginCookie(t, routes, first.Email, account.User)
	other := loginCookie(t, routes, second.Email, account.User)
	const path = "/internal/admin/operators"
	const body = `{"name":"普通 API","base_url":"https://quality.example.test/service"}`
	requireStatus(t, keyedConsolePost(routes, path, member, consoleOrigin, "member", body), http.StatusForbidden)
	requireStatus(t, keyedConsolePost(routes, path, platform, otherOrigin, "origin", body), http.StatusForbidden)
	requireStatus(t, keyedConsolePost(routes, path, platform, consoleOrigin, "direct", registrationBody), http.StatusBadRequest)
	requireStatus(t, keyedConsolePost(routes, "/internal/operators/mine", member, consoleOrigin, "personal", body), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", "/internal/admin/operator-connections", platform, "", ""), http.StatusNotFound)
	oldConfig := strings.Replace(body, `"base_url":"https://quality.example.test/service"`, `"connection_id":"old"`, 1)
	requireStatus(t, keyedConsolePost(routes, path, platform, consoleOrigin, "old", oldConfig), http.StatusBadRequest)
	responses := parallelCalls(3, func(_ int) *httptest.ResponseRecorder {
		return keyedConsolePost(routes, path, platform, consoleOrigin, "platform", body)
	})
	for _, response := range responses {
		requireStatus(t, response, http.StatusCreated)
		assertOperators(t, response.Body.String(), []string{"普通 API"}, []string{"base_url", "quality.example.test"})
		if response.Body.String() != responses[0].Body.String() {
			t.Fatal("并发重放必须返回同一版本")
		}
	}
	version := registeredVersion(t, responses[0])
	if !strings.HasPrefix(version.ID, "api_") || version.Version != "1" {
		t.Fatal("服务端应分配标识及初始版本")
	}
	if !version.HasDatasetPorts() {
		t.Fatal("普通 API 应采用固定的一进一出数据集端口")
	}
	changed := strings.Replace(body, "普通 API", "另一个算子", 1)
	requireStatus(t, keyedConsolePost(routes, path, platform, consoleOrigin, "platform", changed), http.StatusConflict)
	var count int64
	if err := db.WithContext(t.Context()).Model(&entity.OperatorConfig{}).Where("operator_id = ?", version.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("应仅保存一个私有版本配置")
	}
	for _, cookie := range []*http.Cookie{member, other} {
		list := accountCall(routes, "GET", "/internal/operators", cookie, "", "")
		requireStatus(t, list, http.StatusOK)
		assertOperators(t, list.Body.String(), []string{version.ID, "UNAVAILABLE"}, []string{"base_url", "quality.example.test"})
	}
}

// TestHTTPRegistration 验证只接受服务前缀，固定版本私有保存，公共目录不回显。
func TestHTTPRegistration(t *testing.T) {
	routes, db, platform, _, member := permissionsFixture(t)
	const endpoint = "https://private-quality.example.test/service"
	for _, test := range []struct {
		id   string
		url  string
		want int
	}{
		{"http-standard", endpoint + "/", http.StatusCreated},
		{"http-empty", "", http.StatusBadRequest},
		{"http-plain", "http://quality.example.test", http.StatusBadRequest},
		{"http-query", endpoint + "?token=private", http.StatusBadRequest},
		{"http-userinfo", "https://key@quality.example.test", http.StatusBadRequest},
		{"http-private", "https://127.0.0.1", http.StatusForbidden},
	} {
		// 登记只校验格式，因此隔离测试域不需要可达。
		t.Run(test.id, func(t *testing.T) {
			body, err := json.Marshal(operator.Registration{
				Name:    "录制检查 API",
				BaseURL: test.url,
			})
			if err != nil {
				t.Fatal(err)
			}
			result := keyedConsolePost(routes, "/internal/admin/operators", platform, consoleOrigin, test.id, string(body))
			requireStatus(t, result, test.want)
			if test.want != http.StatusCreated {
				return
			}
			var row entity.OperatorConfig
			version := registeredVersion(t, result)
			if err := db.WithContext(t.Context()).Where("operator_id = ? AND version = ?", version.ID, version.Version).Take(&row).Error; err != nil {
				t.Fatal("未保存私有 API 配置")
			}
			var config operator.InvocationConfig
			if err := json.Unmarshal(row.Endpoint, &config); err != nil || config != (operator.InvocationConfig{Kind: operator.APIKind, BaseURL: endpoint}) {
				t.Fatal("保存的普通 API 配置与登记声明不一致")
			}
		})
	}
	cookie := loginCookie(t, routes, member.Email, account.User)
	result := accountCall(routes, "GET", "/internal/operators?limit=100", cookie, "", "")
	requireStatus(t, result, http.StatusOK)
	assertOperators(t, result.Body.String(), []string{"录制检查 API", operator.APICategory, operator.LeRobotDataset}, []string{"base_url", endpoint})
}

// registeredVersion 提取网关生成的公开版本，供断言和私有行核对。
func registeredVersion(t *testing.T, response *httptest.ResponseRecorder) operator.Version {
	t.Helper()
	var version operator.Version
	if err := json.Unmarshal(response.Body.Bytes(), &version); err != nil || version.ID == "" {
		t.Fatal("登记未返回算子版本")
	}
	return version
}

// TestOperatorProbePermissions 验证连接测试只接受管理员的同源请求，并拒绝私网目标。
func TestOperatorProbePermissions(t *testing.T) {
	routes, _, platform, member, _ := permissionsFixture(t)
	cookie := loginCookie(t, routes, member.Email, account.User)
	const path = "/internal/admin/operators/test-connection"
	const body = `{"base_url":"https://127.0.0.1"}`
	requireStatus(t, keyedConsolePost(routes, path, cookie, consoleOrigin, "", body), http.StatusForbidden)
	requireStatus(t, keyedConsolePost(routes, path, platform, otherOrigin, "", body), http.StatusForbidden)
	response := keyedConsolePost(routes, path, platform, consoleOrigin, "", body)
	requireStatus(t, response, http.StatusForbidden)
	assertOperators(t, response.Body.String(), []string{"NO_ALLOWED_ROUTE"}, []string{"127.0.0.1"})
	requireStatus(t, keyedConsolePost(routes, path, platform, consoleOrigin, "", `{"base_url":"https://example.test","path":"/invoke"}`), http.StatusBadRequest)
}

// keyedConsolePost 通过真实路由发送携带同源会话及幂等键的请求。
func keyedConsolePost(routes http.Handler, path string, cookie *http.Cookie, origin, key, body string) *httptest.ResponseRecorder {
	return keyedConsoleRequest(routes, http.MethodPost, path, cookie, origin, key, body)
}

// keyedConsoleRequest 构造携带幂等键的登录态请求。
func keyedConsoleRequest(routes http.Handler, method, path string, cookie *http.Cookie, origin, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	request.Header.Set("Idempotency-Key", key)
	request.AddCookie(cookie)
	result := httptest.NewRecorder()
	routes.ServeHTTP(result, request)
	return result
}
