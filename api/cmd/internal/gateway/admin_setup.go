// 本文件只为已授权的首次设置调用随网关交付的迁移程序，不通过命令参数传递凭证。
package gateway

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/account"
)

// adminMigration 将一份账号配置写入私有管道，固定使用网关同目录下的迁移程序。
func adminMigration(databaseURL string) account.AdminMigration {
	return func(ctx context.Context, user account.CreateInput) error {
		executable, err := os.Executable()
		if err != nil {
			return logging.Diagnose(err, logging.ProcessFailure("migration", "locate_migrate", err))
		}
		cfg := config.AdminConfig{
			DatabaseURL: databaseURL,
			Name:        user.Name,
			Email:       user.Email,
			Password:    user.Password,
		}
		data, err := cfg.MigrationInput()
		if err != nil {
			return logging.Diagnose(err, logging.Failure{
				Component: "migration",
				Operation: "encode_admin",
				Reason:    "invalid_configuration",
			})
		}
		defer clear(data)
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		command := exec.CommandContext(ctx, filepath.Join(filepath.Dir(executable), "migrate"), "-config", "-")
		command.Stdin = bytes.NewReader(data)
		command.Stderr = os.Stderr
		if err := command.Start(); err != nil {
			return logging.Diagnose(err, logging.ProcessFailure("migration", "start_admin_setup", err))
		}
		logging.FromContext(ctx).InfoContext(ctx, "account.setup_started", "migration_pid", command.Process.Pid)
		if err := command.Wait(); err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return logging.Diagnose(err, logging.ProcessFailure("migration", "initialize_admin", err))
		}
		return nil
	}
}
