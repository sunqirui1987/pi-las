// 本文件为真实控制台路由创建登录态写入请求。
package main_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
)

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
