// 本文件验证同源代理的请求边界和拒绝时的脱敏结算。
package router

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
)

// TestConsoleOrigin 覆盖固定入口、HTTPS 代理、开发别名及跨站或歧义头。
func TestConsoleOrigin(t *testing.T) {
	const local = "http://127.0.0.1:3000"
	const public = "https://las.example.test"
	const dynamic = "same-origin"
	for _, tc := range []struct {
		name       string
		configured string
		origin     string
		host       string
		site       string
		allowed    bool
	}{
		{"fixed", public, public, "", "", true},
		{"fixed-other", public, "https://other.test", "other.test", "same-origin", false},
		{"local", local, local, "127.0.0.1:3000", "same-origin", true},
		{"localhost", local, "http://localhost:3000", "localhost:3000", "same-origin", true},
		{"ipv6", local, "http://[::1]:3000", "[::1]:3000", "same-origin", true},
		{"port", local, "http://localhost:3001", "localhost:3001", "same-origin", false},
		{"cross-alias", local, local, "localhost:3000", "same-origin", false},
		{"docker-https", local, public, "las.example.test", "same-origin", true},
		{"https", dynamic, public, "las.example.test", "same-origin", true},
		{"cleartext", dynamic, "http://localhost:3000", "localhost:3000", "same-origin", false},
		{"nonlocal", local, "http://example.test:3000", "example.test:3000", "same-origin", false},
		{"missing", dynamic, "", "las.example.test", "same-origin", false},
		{"null", dynamic, "null", "las.example.test", "same-origin", false},
		{"path", dynamic, public + "/", "las.example.test", "same-origin", false},
		{"mismatch", dynamic, public, "other.test", "same-origin", false},
		{"spoofed-host", dynamic, public, "las.example.test", "", false},
		{"no-host", dynamic, public, "", "same-origin", false},
		{"same-site", dynamic, public, "las.example.test", "same-site", false},
		{"cross-site", public, public, "las.example.test", "cross-site", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/internal/auth/login", nil)
			for key, value := range map[string]string{"Origin": tc.origin, "X-Forwarded-Host": tc.host, "Sec-Fetch-Site": tc.site} {
				if value != "" {
					req.Header.Set(key, value)
				}
			}
			if allowedConsoleOrigin(req, tc.configured) != tc.allowed {
				t.Fatal("控制台原点判断错误")
			}
			if tc.allowed {
				for key, values := range req.Header {
					duplicate := req.Clone(t.Context())
					duplicate.Header.Add(key, values[0])
					if allowedConsoleOrigin(duplicate, tc.configured) {
						t.Fatalf("未拒绝重复的 %s", key)
					}
				}
			}
		})
	}
}

// TestConsoleOriginRejectionLog 确认写入拒绝在身份认证前结算，响应与唯一日志共用编号。
func TestConsoleOriginRejectionLog(t *testing.T) {
	var logs bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&logs))
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/internal/auth/login", strings.NewReader("private-log-payload"))
	req.Header.Set("Cookie", "session=private-log-cookie")
	req.Header.Set("Origin", "https://private-log.example.test")
	req.Header.Set("X-Forwarded-Host", "other.example.test")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	response := httptest.NewRecorder()
	New(nil, "same-origin", Handlers{}).ServeHTTP(response, req)
	var event map[string]any
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	id := response.Header().Get(handler.RequestIDHeader)
	if response.Code != http.StatusForbidden || id == "" || event["request_id"] != id || event["actor_id"] != nil ||
		event["outcome"] != "rejected" || event["code"] != "FORBIDDEN" || strings.Contains(logs.String()+response.Body.String(), "private-log") {
		t.Fatal("原点拒绝日志缺少关联信息或泄漏了请求内容")
	}
}
