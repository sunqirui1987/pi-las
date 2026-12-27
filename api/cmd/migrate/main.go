// Package main 提供显式数据库初始化命令，不启动 HTTP 服务。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
)

// migrationTimeout 限制迁移锁等待与结构部署的总时间。
const migrationTimeout = 2 * time.Minute

// main 处理信号，迁移或清理失败时返回非零状态。
func main() {
	configPath := flag.String("config", config.DefaultPath, "YAML 配置文件")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *configPath); err != nil {
		slog.Error("数据库初始化失败", "error", err)
		os.Exit(1)
	}
	slog.Info("工作台数据库结构就绪")
}

// run 先初始化或核验当前结构，再按可选配置初始化平台管理员。
func run(ctx context.Context, configPath string) (err error) {
	cfg, err := config.LoadMigration(configPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	db, err := model.InitDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, model.CloseDB(db))
	}()
	if err := migration.Apply(ctx, db); err != nil {
		return err
	}
	if cfg.Email == "" {
		return nil
	}
	accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
	if err := accounts.Bootstrap(ctx, account.CreateInput{
		Email: cfg.Email, Name: cfg.Name, Password: cfg.Password,
	}); err != nil {
		return fmt.Errorf("工作台结构已就绪，初始化平台管理员失败: %w", err)
	}
	return nil
}
