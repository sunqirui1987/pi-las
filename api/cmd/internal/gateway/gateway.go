// Package gateway 装配网关依赖，管理 HTTP、执行器和开发控制台的生命周期。
package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/router"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/service/capture/ros2"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/datasetbatch"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/chatcompletions"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/taskcenter"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/training"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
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
	clientKey, err := credentialKey(configPath, clientKeyFile)
	if err != nil {
		return gatewayFailure(err, "load_client_key", "credential_key_unavailable", err.Error())
	}
	tokenService, err := admin.NewClientTokenService(tokens, clientKey)
	if err != nil {
		return gatewayFailure(err, "configure_client_keys", "assembly_failed", "")
	}
	authenticator := auth.NewClientAuthenticator(tokens)
	accountRepository := store.NewAccountRepository(database)
	accounts := account.NewAccountService(accountRepository)
	accountHandler := handler.NewAccountHandler(accounts)
	modelKey, err := credentialKey(configPath, modelConnectionKeyFile)
	if err != nil {
		return gatewayFailure(err, "load_model_key", "credential_key_unavailable", err.Error())
	}
	modelConnections, err := store.NewModelConnectionRepository(database, modelKey)
	if err != nil {
		return gatewayFailure(err, "configure_model_repository", "assembly_failed", "")
	}
	lakeKey, err := credentialKey(configPath, lasConnectionKeyFile)
	if err != nil {
		return gatewayFailure(err, "load_las_key", "credential_key_unavailable", err.Error())
	}
	lake, err := store.NewLASConnectionRepository(database, lakeKey)
	if err != nil {
		return gatewayFailure(err, "configure_las_repository", "assembly_failed", "")
	}
	bindings := store.NewOperatorBindingRepository(modelConnections, lake)
	receipts := store.NewReceiptRepository(database)
	captures := store.NewCaptureRepository(database)
	videoModel := chatcompletions.NewVideoModel(modelConnections, modelconnection.NewHTTPClient())
	registry := store.NewOperatorRegistry(database)
	lakeClient := las.NewClient(lake, modelconnection.NewHTTPClient(), net.DefaultResolver)
	publishedTasks := builtin.Tasks(videoModel, net.DefaultResolver, lakeClient)
	taskCatalog, err := operator.NewTaskCatalog(registry, publishedTasks...)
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
	if err := sealCredentialKeys(configPath); err != nil {
		return gatewayFailure(err, "seal_keys", "credential_key_unavailable", err.Error())
	}
	grants, err := store.NewKodoRepository(database, kodoKey)
	if err != nil {
		return gatewayFailure(err, "configure_storage_repository", "assembly_failed", "")
	}
	objects := kodo.NewClient(grants)
	writer := kodo.NewResultWriter(grants)
	recordings := capture.NewService(captures, writer, tokens, cfg.ROS2.DomainID)
	repository := store.NewDatasetRepository(database)
	datasets := dataset.NewDatasetService(repository, objects, writer, recordings)
	datasetHandler := handler.NewDatasetHandler(datasets, receipts)
	tasks := operatortask.NewTaskService(taskCatalog, bindings, store.NewOperatorTaskRepository(database), accounts, tokens, datasets)
	nodes, err := worknode.NewService(tasks, published)
	if err != nil {
		return gatewayFailure(err, "configure_work_nodes", "assembly_failed", "")
	}
	runRepo := store.NewWorkflowRunRepository(database)
	flows := workflow.NewService(db, nodes, runRepo)
	runs := flowrun.NewService(flows, datasets, accounts, runRepo, nodes)
	batches := datasetbatch.NewService(store.NewBatchRepository(database), datasets, flows, runs, accounts)
	connections := admin.NewConnectionService(grants, modelConnections, lake, kodo.NewRegionResolver())
	routes := router.Handlers{
		Connections:   handler.NewConnectionHandler(connections),
		Tokens:        handler.NewClientTokenHandler(tokenService),
		Accounts:      accountHandler,
		OperatorTasks: handler.NewOperatorTaskHandler(tasks, receipts),
		TaskCenter:    handler.NewTaskCenterHandler(taskcenter.NewService(store.NewTaskCenterRepository(database), taskCatalog), receipts),
		Datasets:      datasetHandler,
		Training:      handler.NewTrainingHandler(training.NewTrainingService(store.NewTrainingRepository(database), datasets, accounts, tokens), receipts),
		Batches:       handler.NewBatchHandler(batches, receipts),
		Captures:      handler.NewCaptureHandler(recordings, datasets, receipts),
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
	process := ros2.NewProcess(cfg.ROS2.Runtime, cfg.ROS2.DomainID)
	receivers := capture.NewReceiver(captures, recordings, database, process)
	conversions := dataset.NewConversionWorker(datasets, accounts)
	// 分区检查有独立的并发上限，避免云端慢请求阻塞另一批次。转换仍按网关串行控制内存。
	background := workerGroup{workers, receivers, conversions, receiptCleanup{receipts: receipts}}
	for range min(2, cfg.TaskConcurrency) {
		background = append(background, batches)
	}
	return serveStack(ctx, server, listener, background, frontend)
}

// gatewayFailure 补充入口操作，保留依赖已提供的诊断。detail 只接受已审计的本地文案。
func gatewayFailure(err error, operation, reason, detail string) error {
	return logging.DiagnoseIfMissing(err, logging.Failure{Component: "gateway", Operation: operation, Reason: reason, Detail: detail})
}

// loggerContext 让 HTTP 继续用自己的取消边界，在关停期间允许已接入请求完成。
func loggerContext(logger *slog.Logger) context.Context {
	return logging.WithLogger(context.Background(), logger)
}
