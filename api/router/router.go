// Package router 装配 HTTP 路由与认证，不创建业务依赖。
package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/admin"
	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
)

// Handlers 保存入口已装配的 HTTP 处理器，不负责创建业务依赖。
type Handlers struct {
	Admin             *admin.Service
	AssistantSettings *assistant.SettingsService
	Assistant         *handler.AssistantHandler
	Accounts          *handler.AccountHandler
	Workflows         *handler.WorkflowHandler
	Runs              *handler.ExecutionHandler
	Operators         *handler.OperatorHandler
	ModelTests        *handler.ModelTestHandler
	Datasets          *handler.DatasetHandler
	Releases          *handler.ReleaseHandler
	Tokens            *handler.ProjectTokenHandler
}

// New 注册控制台和客户路由，分别验证会话与项目令牌。
func New(authenticator *auth.ProjectAuthenticator, origin string, handlers Handlers) http.Handler {
	mux := http.NewServeMux()
	registerConsole(mux, origin, handlers)
	registerPublic(mux, authenticator, handlers)
	mux.HandleFunc("GET /healthz", health)
	return mux
}

// health 表示 HTTP 进程已通过启动检查，不探测云服务。
func health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
