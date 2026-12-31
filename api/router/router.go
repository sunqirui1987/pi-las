// Package router 装配 HTTP 路由与认证，不创建业务依赖。
package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/handler"
)

// Handlers 保存入口已装配的 HTTP 处理器，不负责创建业务依赖。
type Handlers struct {
	Training      *handler.TrainingHandler
	Batches       *handler.BatchHandler
	Captures      *handler.CaptureHandler
	Connections   *handler.ConnectionHandler
	Accounts      *handler.AccountHandler
	OperatorTasks *handler.OperatorTaskHandler
	TaskCenter    *handler.TaskCenterHandler
	Datasets      *handler.DatasetHandler
	Workflows     *handler.WorkflowHandler
	Tokens        *handler.ClientTokenHandler
}

// New 注册控制台和客户路由，分别验证会话与客户令牌。
func New(authenticator *auth.ClientAuthenticator, origin string, handlers Handlers) http.Handler {
	mux := http.NewServeMux()
	registerConsole(mux, origin, handlers)
	registerPublic(mux, authenticator, handlers)
	mux.HandleFunc("GET /healthz", health)
	return observeHTTP(mux)
}

// health 表示 HTTP 进程已通过启动检查，不探测云服务。
func health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
