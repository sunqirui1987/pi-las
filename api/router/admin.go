// 本文件集中注册管理接口，全部复用同一原点、会话与平台权限检查。
package router

import "net/http"

// registerAdmin 只注册管理员入口，业务服务仍按认证身份核对工作台。
func registerAdmin(mux *http.ServeMux, handlers Handlers, platform func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /internal/admin/model-connection", platform(handlers.Connections.ReadModelConnection))
	mux.Handle("PUT /internal/admin/model-connection", platform(handlers.Connections.SaveModelConnection))
	mux.Handle("GET /internal/admin/las-connection", platform(handlers.Connections.ReadLASConnection))
	mux.Handle("PUT /internal/admin/las-connection", platform(handlers.Connections.SaveLASConnection))
	mux.Handle("GET /internal/admin/users", platform(handlers.Accounts.ListUsers))
	mux.Handle("POST /internal/admin/users", platform(handlers.Accounts.CreateUser))
	mux.Handle("PUT /internal/admin/users/{user}/password", platform(handlers.Accounts.ResetMemberPassword))
	mux.Handle("PATCH /internal/admin/users/{user}", platform(handlers.Accounts.UserStatus))
	mux.Handle("GET /internal/admin/storage", platform(handlers.Connections.ListGrants))
	mux.Handle("GET /internal/admin/storage/{id}", platform(handlers.Connections.GrantSettings))
	mux.Handle("POST /internal/admin/storage", platform(handlers.Connections.SaveGrant))
	mux.Handle("PUT /internal/admin/storage/{id}", platform(handlers.Connections.SaveGrant))
	mux.Handle("PATCH /internal/admin/storage/{id}", platform(handlers.Connections.GrantStatus))
	mux.Handle("GET /internal/admin/tokens", platform(handlers.Tokens.List))
	mux.Handle("POST /internal/admin/tokens", platform(handlers.Tokens.Issue))
	mux.Handle("DELETE /internal/admin/tokens/{id}", platform(handlers.Tokens.Revoke))
}
