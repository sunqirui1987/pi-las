package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/auth"
)

// registerPublic 注册客户协议接口；项目身份只来自 Bearer 令牌。
func registerPublic(mux *http.ServeMux, authenticator *auth.ProjectAuthenticator, handlers Handlers) {
	protected := func(next http.HandlerFunc) http.Handler {
		return projectIdentity(authenticator, next)
	}
	mux.Handle("POST /v1/workflows/{workflow_id}/runs", protected(handlers.Runs.SubmitWorkflow))
	mux.Handle("POST /v1/operators/{operator_id}/versions/{operator_version}/runs", protected(handlers.Runs.SubmitOperator))
	mux.Handle("GET /v1/runs/{run_id}", protected(handlers.Runs.GetClient))
}
