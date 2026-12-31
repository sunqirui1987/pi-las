// 本文件注册使用客户令牌的 API 路由。
package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// clientOperatorPoll 是客户 API 的算子回执查询路由。
const clientOperatorPoll = "POST /v1/operators/poll"

// registerPublic 注册客户协议接口；工作台身份只来自 Bearer 令牌。
func registerPublic(mux *http.ServeMux, authenticator *auth.ClientAuthenticator, handlers Handlers) {
	protected := func(next http.HandlerFunc) http.Handler {
		return clientIdentity(authenticator, next)
	}
	if handlers.Captures != nil {
		mux.Handle("POST /v1/captures/{recording_id}", protected(handlers.Captures.Receive))
	}
	if training := handlers.Training; training != nil {
		mux.Handle("GET /v1/training/{plan_id}/{alias}", protected(training.Read))
		mux.Handle("GET /v1/training/{plan_id}/{alias}/{part}", protected(training.Read))
	}
	if handlers.OperatorTasks != nil {
		mux.Handle("POST /v1/operators/submit", protected(handlers.OperatorTasks.Submit(operatortask.ClientTask)))
		mux.Handle(clientOperatorPoll, protected(handlers.OperatorTasks.Poll(operatortask.ClientTask)))
	}
}
