// Package main 在指定工作台验证管理员并同步平台连接，不签发会话、不执行迁移。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/cmd/internal/gateway"
	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/operator/las"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/store"
)

// request 仅由本地命令通过标准输入传递，禁止记录或回显正文。
type request struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Model    *struct {
		BaseURL      string `json:"base_url"`
		APIKey       string `json:"api_key"`
		DefaultModel string `json:"default_model"`
	} `json:"MODEL"`
	LAS *struct {
		APIKey string `json:"las_default_api_key"`
	} `json:"LAS"`
	Recording *admin.GrantInput `json:"QINIU_RECORDING"`
	Result    *admin.GrantInput `json:"QINIU_RESULT"`
}

// main 仅输出安全错误和本次操作编号，不把密码放入命令参数。
func main() {
	path := flag.String("config", config.DefaultPath, "工作台配置路径")
	flag.Parse()
	logger := logging.New(os.Stderr).With("process", "configure", "operation_id", domain.ID("cfg_"))
	ctx, cancel := context.WithTimeout(logging.WithLogger(context.Background(), logger), time.Minute)
	defer cancel()
	if err := run(ctx, *path, os.Stdin); err != nil {
		logger.LogAttrs(ctx, slog.LevelError, "configure.failed", logging.ErrorAttrs(err)...)
		var problem *domain.Error
		if errors.As(err, &problem) {
			fmt.Fprintln(os.Stderr, problem.Message)
		}
		os.Exit(1)
	}
	logger.InfoContext(ctx, "configure.completed")
}

// run 严格校验输入和结构，再通过账号服务验证真实管理员，权限不足时不生成密钥。
func run(ctx context.Context, path string, source io.Reader) (err error) {
	var input request
	reader := &io.LimitedReader{R: source, N: 1 << 20}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || reader.N == 0 {
		return domain.Problem("INVALID_INPUT", "settings", "平台配置输入无效")
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	db, err := model.InitDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, model.CloseDB(db))
	}()
	if err := migration.Check(ctx, db); err != nil {
		return err
	}
	database := store.NewDatabase(db)
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	profile, err := accounts.VerifyMember(ctx, input.Email, input.Password)
	if err != nil {
		return err
	}
	ctx = auth.WithIdentity(ctx, account.WorkspaceIdentity(profile))
	service, err := gateway.OpenAdminConnections(ctx, path, database)
	if err != nil {
		return err
	}
	return service.SyncConnections(ctx, admin.ConnectionInput{
		Model:     (*modelconnection.Update)(input.Model),
		LAS:       (*las.Credentials)(input.LAS),
		Recording: input.Recording,
		Result:    input.Result,
	})
}
