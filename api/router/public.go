package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// registerPublic 注册客户协议接口；工作台身份只来自 Bearer 令牌。
func registerPublic(mux *http.ServeMux, authenticator *auth.ClientAuthenticator, handlers Handlers) {
	protected := func(next http.HandlerFunc) http.Handler {
		return clientIdentity(authenticator, next)
	}
	if handlers.OperatorTasks != nil {
		mux.Handle("POST /v1/operators/submit", protected(handlers.OperatorTasks.Submit(operatortask.ClientTask)))
		mux.Handle("POST /v1/operators/poll", protected(handlers.OperatorTasks.Poll(operatortask.ClientTask)))
	}
}
