// Package gateway 装配网关依赖，管理 HTTP、执行器和开发控制台的生命周期。
package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/sunqirui1987/pi-las/api/admin"
	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/router"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/clienttoken"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/chatcompletions"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/taskcenter"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	nodebuiltin "github.com/sunqirui1987/pi-las/api/service/worknode/builtin"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
)

const (
	startupTimeout  = 10 * time.Second
	shutdownTimeout = 15 * time.Second
)

// Run 校验配置和当前表结构后装配 HTTP 与执行器，不隐式建表。
func Run(ctx context.Context, configPath string, force, dev bool) (err error) {
	logger := logging.FromContext(ctx)
	cfg, err := config.Load(configPath)
	if err != nil {
		return gatewayFailure(err, "load_configuration", "invalid_configuration", err.Error())
	}
	var development developmentStack
	if dev {
		development, err = newDevelopmentStack(cfg)
		if err != nil {
			return gatewayFailure(err, "validate_development", "invalid_configuration", err.Error())
		}
	}
	startup, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	db, err := model.InitDB(startup, cfg.DatabaseURL)
	if err != nil {
		return gatewayFailure(err, "connect_postgres", "connection_failed", "")
	}
	defer func() {
		if closeErr := model.CloseDB(db); closeErr != nil {
			failure := gatewayFailure(closeErr, "close_postgres", "close_failed", closeErr.Error())
			if err != nil {
				logger.LogAttrs(ctx, slog.LevelError, "gateway.cleanup_failed", logging.ErrorAttrs(failure)...)
			}
			err = errors.Join(err, failure)
		}
	}()
	if err := migration.Check(startup, db); err != nil {
		return gatewayFailure(err, "check_schema", "schema_check_failed", "")
	}
	logger.InfoContext(ctx, "gateway.database_ready")
	database := store.NewDatabase(db)
	tokens := store.NewClientTokenRepository(database)
	authenticator := auth.NewClientAuthenticator(tokens)
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	accountHandler := handler.NewAccountHandler(accounts, strings.HasPrefix(cfg.ConsoleOrigin, "https://"))
	modelKey, err := credentialKey(configPath, modelConnectionKeyFile)
	if err != nil {
		return gatewayFailure(err, "load_model_key", "credential_key_unavailable", err.Error())
	}
	modelConnections, err := store.NewModelConnectionRepository(database, modelKey)
	if err != nil {
		return gatewayFailure(err, "configure_model_repository", "assembly_failed", "")
	}
	verification := store.NewOperatorVerificationRepository(modelConnections)
	receipts := store.NewReceiptRepository(database)
	videoModel := chatcompletions.NewVideoModel(modelConnections, modelconnection.NewHTTPClient())
	registry := store.NewOperatorRegistry(database)
	taskCatalog, err := operator.NewTaskCatalog(registry, builtin.Tasks(videoModel, net.DefaultResolver)...)
	if err != nil {
		return gatewayFailure(err, "configure_operator_tasks", "assembly_failed", "")
	}
	published, err := taskCatalog.PublishedDefinitions(startup)
	if err != nil {
		return gatewayFailure(err, "check_operator_registry", "registration_check_failed", "")
	}
	cancel()
	kodoKey, err := credentialKey(configPath, kodoKeyFile)
	if err != nil {
		return gatewayFailure(err, "load_storage_key", "credential_key_unavailable", err.Error())
	}
	grants, err := store.NewKodoRepository(database, kodoKey)
	if err != nil {
		return gatewayFailure(err, "configure_storage_repository", "assembly_failed", "")
	}
	objects := kodo.NewClient(grants)
	repository := store.NewDatasetRepository(database)
	datasets := dataset.NewDatasetService(repository, objects)
	datasetHandler := handler.NewDatasetHandler(datasets, receipts)
	tasks := operatortask.NewTaskService(taskCatalog, verification, store.NewOperatorTaskRepository(database), accounts, tokens, datasets)
	nodes, err := worknode.NewService(tasks, published, nodebuiltin.Definitions()...)
	if err != nil {
		return gatewayFailure(err, "configure_work_nodes", "assembly_failed", "")
	}
	flows := workflow.NewService(db, nodes)
	runs := workflow.NewRunService(flows, datasets, accounts, store.NewWorkflowRunRepository(database), nodes)
	settings := admin.NewService(accounts, grants, modelConnections, kodo.NewRegionResolver())
	routes := router.Handlers{
		Admin:         settings,
		Tokens:        handler.NewClientTokenHandler(clienttoken.NewService(tokens)),
		Accounts:      accountHandler,
		OperatorTasks: handler.NewOperatorTaskHandler(taskCatalog, tasks, receipts),
		TaskCenter:    handler.NewTaskCenterHandler(taskcenter.NewService(store.NewTaskCenterRepository(database), taskCatalog)),
		Datasets:      datasetHandler,
		Workflows:     handler.NewWorkflowHandler(flows, nodes, runs, receipts),
	}
	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           router.New(authenticator, cfg.ConsoleOrigin, routes),
		BaseContext:       func(net.Listener) context.Context { return loggerContext(logger) },
		ErrorLog:          httpErrorLog(logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}
	listener, err := listenHTTP(ctx, server.Addr, force)
	if err != nil {
		return gatewayFailure(err, "bind_http", listenFailureReason(err), "")
	}
	var frontend func(context.Context) error
	if dev {
		frontend = development.runFrontend
	}
	queue := store.NewTaskQueueRepository(database)
	workers := taskqueue.NewPool(queue, tasks, runs, cfg.TaskConcurrency)
	return serveStack(ctx, server, listener, workers, frontend)
}

// gatewayFailure 补充入口操作，保留依赖已提供的诊断。detail 只接受已审计的本地文案。
func gatewayFailure(err error, operation, reason, detail string) error {
	return logging.DiagnoseIfMissing(err, logging.Failure{Component: "gateway", Operation: operation, Reason: reason, Detail: detail})
}

// loggerContext 让 HTTP 继续用自己的取消边界，在关停期间允许已接入请求完成。
func loggerContext(logger *slog.Logger) context.Context {
	return logging.WithLogger(context.Background(), logger)
}
