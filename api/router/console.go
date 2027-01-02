// 本文件注册控制台路由并为需要登录的入口附加授权。
package router

import (
	"net/http"

	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

const (
	consoleOperatorPoll = "POST /internal/operators/poll"
	consoleTaskList     = "GET /internal/tasks"
)

// registerConsole 注册浏览器接口；业务写入先校验原点，再读取会话。
func registerConsole(mux *http.ServeMux, origin string, handlers Handlers) {
	accounts := handlers.Accounts
	datasets := handlers.Datasets

	// 登录与退出同样校验原点；退出允许已过期或已被替换的 Cookie。
	mux.Handle("POST /internal/auth/login", consoleOrigin(origin, accounts.Login))
	mux.Handle("POST /internal/auth/logout", consoleOrigin(origin, accounts.Logout))
	mux.HandleFunc("GET /internal/auth/me", accounts.Current)
	protected := func(next http.HandlerFunc) http.Handler {
		return consoleOrigin(origin, consoleIdentity(accounts, false, next))
	}

	platform := func(next http.HandlerFunc) http.Handler {
		return consoleOrigin(origin, consoleIdentity(accounts, true, next))
	}
	mux.Handle("PUT /internal/auth/password", protected(accounts.ChangePassword))
	mux.Handle("GET /internal/tokens", protected(handlers.Tokens.List))
	mux.Handle("POST /internal/tokens/display", protected(handlers.Tokens.Display))
	mux.Handle("POST /internal/tokens/{id}/display", protected(handlers.Tokens.Display))
	mux.Handle("POST /internal/tokens", protected(handlers.Tokens.Issue))
	registerAdmin(mux, handlers, platform)
	if training := handlers.Training; training != nil {
		mux.Handle("POST /internal/training/preview", protected(training.Preview))
		mux.Handle("POST /internal/training/plans", protected(training.Create))
		mux.Handle("GET /internal/training/plans", protected(training.List))
		mux.Handle("GET /internal/training/plans/{plan_id}", protected(training.List))
		mux.Handle("DELETE /internal/training/plans/{plan_id}", protected(training.Delete))
		mux.Handle("POST /internal/training/plans/{plan_id}/key", protected(training.Bind))
	}
	if recordings := handlers.Captures; recordings != nil {
		mux.Handle("GET /internal/captures", protected(recordings.List))
		mux.Handle("POST /internal/captures", protected(recordings.Create))
		mux.Handle("GET /internal/captures/ros2", protected(recordings.ReceiverOptions))
		mux.Handle("POST /internal/captures/ros2", protected(recordings.LaunchROS))
		mux.Handle("DELETE /internal/captures/{id}", protected(recordings.Delete))
		mux.Handle("GET /internal/captures/{id}/download", protected(recordings.Download))
		mux.Handle("POST /internal/captures/{id}/key", protected(recordings.Bind))
		mux.Handle("POST /internal/captures/{id}/receiver", protected(recordings.Control))
		mux.Handle("POST /internal/captures/{id}/register", protected(recordings.Register))
		mux.Handle("GET /internal/datasets/{dataset_id}/download", protected(recordings.Download))
	}
	if center := handlers.TaskCenter; center != nil {
		mux.Handle(consoleTaskList, protected(center.List))
		mux.Handle("POST /internal/tasks/hide", protected(center.Hide))
		mux.Handle("POST /internal/tasks/restore", protected(center.Restore))
	}
	if flows := handlers.Workflows; flows != nil {
		registerWorkflows(mux, flows, protected)
	}
	if tasks := handlers.OperatorTasks; tasks != nil {
		mux.Handle("GET /internal/operators", protected(tasks.List))
		mux.Handle("GET /internal/operators/{operator_id}", protected(tasks.Detail))
		mux.Handle("POST /internal/operators/test-media", protected(datasets.UploadTestMedia))
		mux.Handle("POST /internal/operators/submit", protected(tasks.Submit(operatortask.ConsoleTask)))
		mux.Handle(consoleOperatorPoll, protected(tasks.Poll(operatortask.ConsoleTask)))
	}

	if batches := handlers.Batches; batches != nil {
		mux.Handle("GET /internal/dataset-batches", protected(batches.List))
		mux.Handle("POST /internal/dataset-batches", protected(batches.Create))
		mux.Handle("GET /internal/dataset-batches/{batch_id}", protected(batches.Page))
		mux.Handle("POST /internal/dataset-batches/{batch_id}/retry", protected(batches.Retry))
	}
	mux.Handle("GET /internal/datasets/result-targets", protected(datasets.Targets))
	mux.Handle("GET /internal/datasets/{dataset_id}/quality", protected(datasets.Quality))
	mux.Handle("POST /internal/datasets/{dataset_id}/reviews", protected(datasets.Review))
	mux.Handle("PUT /internal/datasets/{dataset_id}/export", protected(datasets.Export))
	mux.Handle("GET /internal/datasets", protected(datasets.List))
	mux.Handle("POST /internal/datasets", protected(datasets.ImportDirectory))
	mux.Handle("GET /internal/datasets/locations", protected(datasets.Locations))
	mux.Handle("GET /internal/datasets/directories", protected(datasets.Directories))
	mux.Handle("POST /internal/datasets/directory-check", protected(datasets.CheckDirectory))
	mux.Handle("GET /internal/datasets/{dataset_id}", protected(datasets.Detail))
	mux.Handle("PATCH /internal/datasets/{dataset_id}", protected(datasets.Update))
	mux.Handle("DELETE /internal/datasets/{dataset_id}", protected(datasets.Delete))
	mux.Handle("POST /internal/datasets/{dataset_id}/conversion/retry", protected(datasets.RetryConversion))
	mux.Handle("POST /internal/datasets/{dataset_id}/binding", protected(datasets.BindDirectory))
	mux.Handle("GET /internal/datasets/{dataset_id}/preview", protected(datasets.PreviewDataset))
	mux.Handle("GET /internal/datasets/{dataset_id}/preview/trajectory", protected(datasets.PreviewTrajectory))
	mux.Handle("GET /internal/datasets/{dataset_id}/preview/depth", protected(datasets.PreviewDepth))
	mux.Handle("GET /internal/datasets/{dataset_id}/preview/video", protected(datasets.PreviewVideo))
}
