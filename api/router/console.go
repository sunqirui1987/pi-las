package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/admin"
)

// registerConsole 注册浏览器接口；业务写入先校验原点，再读取会话。
func registerConsole(mux *http.ServeMux, origin string, handlers Handlers) {
	accounts := handlers.Accounts
	workflows := handlers.Workflows
	datasets := handlers.Datasets
	releases := handlers.Releases

	// 登录与退出同样校验原点；退出允许已过期或已被替换的 Cookie。
	mux.Handle("POST /internal/auth/login", consoleOrigin(origin, accounts.Login))
	mux.Handle("POST /internal/auth/logout", consoleOrigin(origin, accounts.Logout))
	mux.Handle("POST /internal/auth/invitations/accept", consoleOrigin(origin, accounts.AcceptInvitation))
	mux.HandleFunc("GET /internal/auth/me", accounts.Current)
	protected := func(next http.HandlerFunc) http.Handler {
		return consoleOrigin(origin, consoleIdentity(accounts, false, next))
	}

	platform := func(next http.HandlerFunc) http.Handler {
		return consoleOrigin(origin, consoleIdentity(accounts, true, next))
	}
	admin.Register(mux, handlers.Admin, platform)
	operatorVersion := "/internal/admin/operators/{operator_id}/versions/{operator_version}"
	mux.Handle("POST "+operatorVersion+"/runs", platform(handlers.Runs.SubmitTest))
	mux.Handle("GET "+operatorVersion+"/runs/{run_id}", platform(handlers.Runs.GetTest))
	mux.Handle("GET "+operatorVersion, platform(handlers.ModelTests.Detail))
	mux.Handle("POST "+operatorVersion+"/tests", platform(handlers.ModelTests.SubmitDataset))
	mux.Handle("GET "+operatorVersion+"/tests/{test_id}", platform(handlers.ModelTests.Get))
	mux.Handle("GET /internal/admin/operator-test-sources", platform(handlers.ModelTests.Sources))
	mux.Handle("GET /internal/admin/operator-test-sources/{dataset_id}", platform(handlers.ModelTests.Preview))
	admin.RegisterAssistant(mux, handlers.AssistantSettings, platform)
	registerCanvasAssistant(mux, handlers.Assistant, protected)
	mux.Handle("GET /internal/operators", protected(handlers.Operators.List))
	mux.Handle("GET /internal/operators/{operator_id}/versions/{operator_version}", protected(handlers.Operators.Version))
	mux.Handle("GET /internal/admin/tokens", platform(handlers.Tokens.List))
	mux.Handle("POST /internal/admin/tokens", platform(handlers.Tokens.Issue))
	mux.Handle("DELETE /internal/admin/tokens/{id}", platform(handlers.Tokens.Revoke))

	mux.Handle("GET /internal/workflows", protected(workflows.List))
	mux.Handle("POST /internal/workflows", protected(workflows.Create))
	mux.Handle("GET /internal/workflows/{workflow_id}", protected(workflows.Draft))
	mux.Handle("PATCH /internal/workflows/{workflow_id}", protected(workflows.Rename))
	mux.Handle("DELETE /internal/workflows/{workflow_id}", protected(workflows.Delete))
	mux.Handle("PUT /internal/workflows/{workflow_id}/draft", protected(workflows.SaveDraft))
	mux.Handle("POST /internal/workflows/{workflow_id}/versions", protected(workflows.PublishDraft))
	mux.Handle("GET /internal/workflows/{workflow_id}/versions/{version}", protected(workflows.Version))
	mux.Handle("POST /internal/workflows/{workflow_id}/runs", protected(handlers.Runs.SubmitWorkflow))
	mux.Handle("GET /internal/workflows/{workflow_id}/runs", protected(handlers.Runs.History))
	mux.Handle("GET /internal/workflows/{workflow_id}/runs/{run_id}", protected(handlers.Runs.GetWorkflow))
	mux.Handle("GET /internal/operators/canvas", protected(handlers.Operators.Canvas))

	mux.Handle("GET /internal/datasets/{dataset_id}/release", protected(releases.Status))
	mux.Handle("POST /internal/datasets/{dataset_id}/release/review", protected(releases.Decide))
	mux.Handle("POST /internal/datasets/{dataset_id}/release/freeze", protected(releases.Freeze))
	mux.Handle("GET /internal/datasets/{dataset_id}/release/download", protected(releases.Download))
	mux.Handle("GET /internal/datasets", protected(datasets.List))
	mux.Handle("POST /internal/datasets", protected(datasets.ImportDirectory))
	mux.Handle("GET /internal/datasets/locations", protected(datasets.Locations))
	mux.Handle("GET /internal/datasets/formats", protected(datasets.Formats))
	mux.Handle("GET /internal/datasets/directories", protected(datasets.Directories))
	mux.Handle("POST /internal/datasets/directory-check", protected(datasets.CheckDirectory))
	mux.Handle("GET /internal/datasets/result-locations", protected(datasets.ResultLocations))
	mux.Handle("POST /internal/datasets/targets", protected(datasets.CreateTarget))
	mux.Handle("GET /internal/datasets/{dataset_id}", protected(datasets.Detail))
	mux.Handle("PATCH /internal/datasets/{dataset_id}", protected(datasets.Update))
	mux.Handle("DELETE /internal/datasets/{dataset_id}", protected(datasets.Delete))
	mux.Handle("POST /internal/datasets/{dataset_id}/binding", protected(datasets.BindDirectory))
	mux.Handle("GET /internal/datasets/{dataset_id}/preview", protected(datasets.PreviewDataset))
}
