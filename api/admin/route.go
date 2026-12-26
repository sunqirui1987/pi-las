// Package admin 提供平台账号、算子发布与存储设置。
package admin

import "net/http"

// Register 注册管理接口，授权和原点检查由网关统一注入。
func Register(mux *http.ServeMux, service *Service, protect func(http.HandlerFunc) http.Handler) {
	h := &settingsHandler{service: service}
	mux.Handle("GET /internal/admin/operators", protect(h.listOperators))
	mux.Handle("POST /internal/admin/operators/test-connection", protect(h.testOperatorConnection))
	mux.Handle("POST /internal/admin/operators", protect(h.registerOperator))
	mux.Handle("POST /internal/admin/operators/managed", protect(h.registerManagedOperator))
	mux.Handle("GET /internal/admin/operators/managed/models", protect(h.managedModels))
	mux.Handle("GET /internal/admin/users", protect(h.listUsers))
	mux.Handle("POST /internal/admin/invitations", protect(h.issueInvitation))
	mux.Handle("PATCH /internal/admin/users/{user}", protect(h.userStatus))
	mux.Handle("GET /internal/admin/storage", protect(h.listGrants))
	mux.Handle("POST /internal/admin/storage", protect(h.saveGrant))
	mux.Handle("PUT /internal/admin/storage/{id}", protect(h.saveGrant))
	mux.Handle("PATCH /internal/admin/storage/{id}", protect(h.grantStatus))
	mux.Handle("PUT /internal/admin/storage/{id}/automation", protect(h.automationRead))
}
