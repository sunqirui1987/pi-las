// 本文件通过实际成员路由与显式存储替身核对上传范围、失败响应和日志。
package router_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// TestConsoleTestMedia 验证成员可上传，跨源、客户令牌、越界和撤权请求不能写入。
func TestConsoleTestMedia(t *testing.T) {
	objects := newEpisodeStorage(t)
	routes := assembleTestRoutes(t, newMemberTestDatabase(t), objects)
	const path = "/internal/operators/test-media"
	const clip = "0000ftypmp42private-test-payload"
	requireStatus(t, call(routes, http.MethodPost, path, publicToken, consoleOrigin, "", clip), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, "https://other.example.test", "", clip), http.StatusForbidden)
	for _, tc := range []struct {
		connection string
		format     string
		size       int64
		status     int
	}{
		{"outside", "mp4", int64(len(clip)), 403},
		{"test", "exe", int64(len(clip)), 400},
		{"test", "mcap", int64(len(clip)), 400},
		{"test", "mp4", 0, 400},
		{"test", "mp4", dataset.MaxTestMediaBytes + 1, 400},
		{"test", "mp4", int64(len(clip)), 201},
		{"test", "mp4", int64(len(clip)), 403},
	} {
		var logs bytes.Buffer
		ctx := logging.WithLogger(t.Context(), logging.New(&logs))
		request := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(clip))
		request.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: consoleToken})
		request.Header.Set("Origin", consoleOrigin)
		request.Header.Set("X-Recording-ID", tc.connection)
		request.Header.Set("X-File-Format", tc.format)
		request.ContentLength = tc.size
		response := httptest.NewRecorder()
		routes.ServeHTTP(response, request)
		requireStatus(t, response, tc.status)
		id := response.Header().Get("X-Request-ID")
		if id == "" || !strings.Contains(logs.String(), id) || strings.Contains(logs.String(), "private-test-") || strings.Contains(logs.String(), consoleToken) {
			t.Fatal("上传日志缺少请求编号或包含敏感内容")
		}
		if tc.status == http.StatusCreated {
			if response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Body.String(), "private-test-token") {
				t.Fatal("未返回禁用缓存的读取地址")
			}
			objects.revoked.Store(true)
		}
	}
}
