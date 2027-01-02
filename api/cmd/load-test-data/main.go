// Package main 验证工作台成员并安装公开录制、数据集和工作流，不启动网关或迁移。
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/cmd/internal/gateway"
	"github.com/sunqirui1987/pi-las/api/config"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
)

// main 只从交互终端收集成员口令，不从参数、配置或环境接受身份。
func main() {
	configPath := flag.String("config", "/config/config.yaml", "工作台 YAML 配置路径")
	samples := flag.String("samples", "/samples", "公开采集数据根目录")
	bindings := flag.String("bindings", "", "仅供验收使用的新建输入清单路径")
	flag.Parse()
	if flag.NArg() != 0 || !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprintln(os.Stderr, "请在交互终端执行 pi-las test_data")
		os.Exit(2)
	}
	logger := logging.New(os.Stderr).With("process", "load-test-data", "import_id", domain.ID("imp_"))
	ctx := logging.WithLogger(context.Background(), logger)
	logger.InfoContext(ctx, "test_data.started")
	if err := run(ctx, *configPath, *samples, *bindings); err != nil {
		logger.LogAttrs(ctx, slog.LevelError, "test_data.failed", logging.ErrorAttrs(err)...)
		var problem *domain.Error
		if errors.As(err, &problem) {
			fmt.Fprintln(os.Stderr, problem.Message)
		}
		os.Exit(1)
	}
	logger.InfoContext(ctx, "test_data.completed")
}

// chooseRoot 只有一个启用录制根时自动选择，多个时只接受本次列表的序号。
func chooseRoot(roots []storage.Location, input *bufio.Reader, out io.Writer) (storage.Location, error) {
	if len(roots) == 0 {
		return storage.Location{}, domain.Problem("NO_ALLOWED_ROUTE", "location", "请在平台管理的存储管理中启用可写的录制来源")
	}
	if len(roots) == 1 {
		return roots[0], nil
	}
	for i, root := range roots {
		fmt.Fprintf(out, "%d. %s/%s\n", i+1, root.Bucket, root.Prefix)
	}
	fmt.Fprint(out, "请选择录制来源编号：")
	line, err := input.ReadString('\n')
	index, parseErr := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || parseErr != nil || index < 1 || index > len(roots) {
		return storage.Location{}, domain.Problem("INVALID_INPUT", "location", "录制来源编号无效，未上传")
	}
	return roots[index-1], nil
}

// run 复用工作台配置、只读密钥和账户权限，凭证校验不签发网页会话。
func run(ctx context.Context, path, samples, bindings string) (err error) {
	cfg, err := config.Load(path)
	if err != nil {
		return logging.Diagnose(err, logging.Failure{Component: "test_data", Operation: "load_configuration", Reason: "invalid_configuration"})
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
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
	input := bufio.NewReader(io.LimitReader(os.Stdin, 1024))
	fmt.Print("工作台成员邮箱：")
	email, err := input.ReadString('\n')
	if err != nil {
		return domain.Problem("INVALID_INPUT", "email", "请输入成员邮箱")
	}
	fmt.Print("密码（输入时不显示）：")
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return domain.Problem("INVALID_INPUT", "password", "未能从终端读取密码")
	}
	profile, err := accounts.VerifyMember(ctx, strings.TrimSpace(email), string(password))
	clear(password)
	if err != nil {
		return err
	}
	actor := account.WorkspaceIdentity(profile)
	ctx = auth.WithIdentity(ctx, actor)
	logger := logging.FromContext(ctx).With("actor_id", actor.Subject, "workspace_id", actor.WorkspaceID)
	ctx = logging.WithLogger(ctx, logger)
	logger.InfoContext(ctx, "test_data.authenticated")
	key, err := gateway.ReadKodoKey(path)
	if err != nil {
		return logging.Diagnose(err, logging.Failure{Component: "test_data", Operation: "load_key", Reason: "credential_key_unavailable"})
	}
	grants, err := store.NewKodoRepository(database, key)
	if err != nil {
		return err
	}
	objects := kodo.NewClient(grants)
	roots, err := objects.ReadLocations(ctx, actor.WorkspaceID)
	if err != nil {
		return err
	}
	root, err := chooseRoot(roots, input, os.Stdout)
	if err != nil {
		return err
	}
	dir, err := os.OpenRoot(samples)
	if err != nil {
		return domain.Problem("INVALID_INPUT", "file", "无法读取测试目录，请检查目录权限")
	}
	defer dir.Close()
	fmt.Printf("正在核对并上传到 %s/%s\n", root.Bucket, storage.SampleFolder(root).Prefix)
	service := dataset.NewSampleService(accounts, objects)
	if err := service.Upload(ctx, root, dir); err != nil {
		return err
	}
	catalog := sampleCatalog{
		accounts: accounts,
		database: database,
		datasets: dataset.NewDatasetService(store.NewDatasetRepository(database), objects, nil, nil),
	}
	return catalog.install(ctx, root, os.Stdout, bindings)
}
