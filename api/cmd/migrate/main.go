// Package main 提供数据库迁移命令，不启动 HTTP 服务。
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
)

// migrationTimeout 限制迁移锁等待与结构部署的总时间。
const migrationTimeout = 2 * time.Minute

// main 处理信号，迁移或清理失败时返回非零状态。
func main() {
	configPath := flag.String("config", config.DefaultPath, "YAML 配置文件，- 表示从标准输入读取")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := logging.New(os.Stderr).With("process", "migrate", "migration_id", domain.ID("mig_"), "migration_pid", os.Getpid())
	ctx = logging.WithLogger(ctx, logger)
	started := time.Now()
	logger.InfoContext(ctx, "migration.started")
	if err := run(ctx, *configPath); err != nil {
		attrs := append(logging.ErrorAttrs(err), slog.Float64("duration_ms", logging.DurationMS(started)))
		logger.LogAttrs(ctx, slog.LevelError, "migration.failed", attrs...)
		os.Exit(1)
	}
	logger.InfoContext(ctx, "migration.completed", "duration_ms", logging.DurationMS(started))
}

// run 迁移数据库，并按配置创建首位平台管理员。
func run(ctx context.Context, configPath string) (err error) {
	cfg, err := config.LoadMigration(configPath)
	if err != nil {
		return migrationFailure(err, "load_configuration", "invalid_configuration", err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	db, err := model.InitDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return migrationFailure(err, "connect_postgres", "connection_failed", "")
	}
	logger := logging.FromContext(ctx)
	defer func() {
		if closeErr := model.CloseDB(db); closeErr != nil {
			failure := migrationFailure(closeErr, "close_postgres", "close_failed", closeErr.Error())
			if err != nil {
				logger.LogAttrs(ctx, slog.LevelError, "migration.cleanup_failed", logging.ErrorAttrs(failure)...)
			}
			err = errors.Join(err, failure)
		}
	}()
	if err := migration.Apply(ctx, db); err != nil {
		return migrationFailure(err, "apply_schema", "schema_migration_failed", "")
	}
	logger.InfoContext(ctx, "migration.schema_ready")
	if cfg.Email == "" {
		return nil
	}
	accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
	if err := accounts.Bootstrap(ctx, account.CreateInput{
		Email: cfg.Email, Name: cfg.Name, Password: cfg.Password,
	}); err != nil {
		return migrationFailure(err, "bootstrap_admin", "admin_initialization_failed", "")
	}
	logger.InfoContext(ctx, "migration.admin_ready")
	return nil
}

// migrationFailure 说明失败阶段，优先保留已分类的 PostgreSQL 原因。
func migrationFailure(err error, operation, reason, detail string) error {
	return logging.DiagnoseIfMissing(err, logging.Failure{Component: "migration", Operation: operation, Reason: reason, Detail: detail})
}
