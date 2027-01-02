// Package main 仅在部署者显式调用时恢复管理员，不启动网关、迁移或初始化账号。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/store"
)

// main 只接受管理容器挂载的配置和标准输入，禁止从命令行参数传入账号凭证。
func main() {
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "请从部署终端执行 pi-las passwd")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := logging.New(os.Stderr).With("process", "recover-admin", "recovery_id", domain.ID("rec_"))
	ctx = logging.WithLogger(ctx, logger)
	logger.InfoContext(ctx, "admin_recovery.started")
	if err := run(ctx, "/config/config.yaml", os.Stdin); err != nil {
		logger.LogAttrs(ctx, slog.LevelError, "admin_recovery.failed", logging.ErrorAttrs(err)...)
		var problem *domain.Error
		if errors.As(err, &problem) {
			fmt.Fprintln(os.Stderr, problem.Message)
		}
		os.Exit(1)
	}
	logger.InfoContext(ctx, "admin_recovery.completed")
}

// run 在打开数据库前读取完整表单，限定检查和更新耗时，关闭连接时保留主错误。
func run(ctx context.Context, path string, input io.Reader) (err error) {
	const maxFormBytes = 1024
	data, err := io.ReadAll(io.LimitReader(input, maxFormBytes+1))
	form := strings.Split(string(data), "\n")
	if len(data) > maxFormBytes {
		return domain.Problem("INVALID_INPUT", "form", "输入内容过大，请缩短邮箱或密码后重试")
	}
	if err != nil || !utf8.Valid(data) || len(form) != 4 || form[3] != "" {
		return domain.Problem("INVALID_INPUT", "form", "请检查邮箱和新密码输入是否完整")
	}
	cfg, err := config.LoadMigration(path)
	if err != nil {
		return logging.Diagnose(err, logging.Failure{
			Component: "admin_recovery", Operation: "load_configuration", Reason: "invalid_configuration",
		})
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := model.InitDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := model.CloseDB(db); closeErr != nil {
			logging.FromContext(ctx).LogAttrs(ctx, slog.LevelError, "admin_recovery.close_failed", logging.ErrorAttrs(closeErr)...)
			err = errors.Join(err, closeErr)
		}
	}()
	if err := migration.Check(ctx, db); err != nil {
		return err
	}
	repo := store.NewAccountRepository(store.NewDatabase(db))
	return account.RecoverAdmin(ctx, repo, form[0], form[1], form[2])
}
