// Package main 装配服务，并在 HTTP 退出后关闭共享数据库连接。
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/sunqirui1987/pi-las/api/admin"
	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/router"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
	"github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/httpdataset"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelrun"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
	"github.com/sunqirui1987/pi-las/api/service/projecttoken"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/store"
)

const (
	startupTimeout  = 10 * time.Second
	shutdownTimeout = 15 * time.Second
)

// main 将退出信号交给服务生命周期，并报告启动或清理失败。
func main() {
	configPath := flag.String("config", config.DefaultPath, "YAML 配置文件")
	force := flag.Bool("force", false, "停止占用本地开发端口的同用户 Go 网关")
	dev := flag.Bool("dev", false, "同时启动统一控制台")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *configPath, *force, *dev); err != nil {
		slog.Error("服务退出", "error", err)
		os.Exit(1)
	}
}

// run 校验配置和当前表结构后装配 HTTP 与执行器，不隐式建表。
func run(ctx context.Context, configPath string, force, dev bool) (err error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	var development developmentStack
	if dev {
		development, err = newDevelopmentStack(cfg)
		if err != nil {
			return err
		}
	}
	startup, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	db, err := model.InitDB(startup, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, model.CloseDB(db))
	}()
	if err := migration.Check(startup, db); err != nil {
		return err
	}
	cancel()
	database := store.NewDatabase(db)
	tokens := store.NewProjectTokenRepository(database)
	authenticator := auth.NewProjectAuthenticator(tokens)
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	accountHandler := handler.NewAccountHandler(accounts, strings.HasPrefix(cfg.ConsoleOrigin, "https://"))
	operatorDirectory := store.NewOperatorDirectory(database)
	catalog := operator.NewCatalog(operatorDirectory)
	receipts := store.NewReceiptRepository(database)
	workflows := workflow.NewWorkflowService(store.NewWorkflowRepository(database), catalog)
	workflowHandler := handler.NewWorkflowHandler(workflows, receipts)
	kodoKey, err := credentialKey(configPath, kodoKeyFile)
	if err != nil {
		return err
	}
	grants, err := store.NewKodoRepository(database, kodoKey)
	if err != nil {
		return err
	}
	objects := kodo.NewClient(grants)
	repository := store.NewDatasetRepository(database)
	datasets := dataset.NewDatasetService(repository, objects)
	releases := dataset.NewReleaseService(datasets, repository, objects)
	targets := dataset.NewTargetService(repository, grants)
	datasetHandler := handler.NewDatasetHandler(datasets, targets, receipts)
	agentKey, err := credentialKey(configPath, agentKeyFile)
	if err != nil {
		return err
	}
	agentSettings, err := store.NewAssistantSettingsRepository(db, agentKey)
	if err != nil {
		return err
	}
	agentConfiguration := assistant.NewSettingsService(agentSettings)
	testData := dataset.NewOperatorTestData(datasets, kodo.NewTestClient(grants), grants)
	modelTests := modeltest.NewService(operatorDirectory, store.NewModelTestRepository(database, grants), accounts, agentConfiguration.ConnectModelTest, testData)
	runData := dataset.NewRunData(repository, kodo.NewRunStorage(grants))
	executors := map[string]execution.OperatorExecutor{
		operator.APIKind:          httpdataset.New(),
		operator.ManagedAgentKind: modelrun.NewExecutor(agentConfiguration.ConnectModelTest),
	}
	runs := execution.NewService(store.NewExecutionRepository(database, grants), workflows, operatorDirectory, runData, targets, accounts, tokens, executors)
	registry := operator.NewRegistry(operatorDirectory, assistant.NewProvisioner(agentConfiguration))
	settings := admin.NewService(accounts, grants, registry, receipts, kodo.NewRegionResolver())
	assistantContext, stopAssistant := context.WithCancel(ctx)
	canvasAssistant := assistant.NewService(assistantContext, agentSettings, store.NewAssistantRepository(database), workflows, catalog, accounts, newAgentClient)
	defer func() {
		stopAssistant()
		err = errors.Join(err, canvasAssistant.Wait())
	}()
	routes := router.Handlers{
		AssistantSettings: agentConfiguration,
		Assistant:         handler.NewAssistantHandler(canvasAssistant),
		Admin:             settings,
		Tokens:            handler.NewProjectTokenHandler(projecttoken.NewService(tokens)),
		Accounts:          accountHandler,
		Workflows:         workflowHandler,
		Runs:              handler.NewExecutionHandler(runs, receipts),
		Operators:         handler.NewOperatorHandler(catalog),
		ModelTests:        handler.NewModelTestHandler(modelTests, receipts),
		Datasets:          datasetHandler,
		Releases:          handler.NewReleaseHandler(releases, receipts),
	}
	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           router.New(authenticator, cfg.ConsoleOrigin, routes),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}
	listener, err := listenHTTP(ctx, server.Addr, force)
	if err != nil {
		return err
	}
	var frontend func(context.Context) error
	if dev {
		frontend = development.runFrontend
	}
	return serveStack(ctx, server, listener, runs, releases, modelTests, frontend)
}

// serve 停止接入并限时等待在途请求，超时则关闭连接。
func serve(ctx context.Context, server *http.Server, listener net.Listener) error {
	if ctx.Err() != nil {
		return listener.Close()
	}
	slog.Info("HTTP 服务已开始监听")
	finished := make(chan error, 1)
	go func() {
		finished <- server.Serve(listener)
	}()
	select {
	case err := <-finished:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		err := server.Shutdown(shutdown)
		if err != nil {
			err = errors.Join(err, server.Close())
		}
		listenErr := <-finished
		if !errors.Is(listenErr, http.ErrServerClosed) {
			err = errors.Join(err, listenErr)
		}
		return err
	}
}

// newAgentClient 固定本轮已读取的全平台连接，不通过浏览器转发凭证。
func newAgentClient(connection assistant.Connection) *managedagents.Client {
	return managedagents.NewClient(managedagents.Config{
		BaseURL:       connection.BaseURL,
		APIKey:        connection.APIKey,
		AgentID:       connection.AgentID,
		Version:       connection.Version,
		EnvironmentID: connection.EnvironmentID,
	})
}
