// Package main 验证工作台成员并安装公开录制、数据集和工作流，不启动网关或迁移。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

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

// sampleRequest 只从父进程管道接收登录凭证与录制根选择，不接受自定义对象路径。
type sampleRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Bucket   string `json:"bucket"`
	Prefix   string `json:"prefix"`
}

// main 核验账号后准备云端样例。标准输出仅向回放程序交付工作流编号和固定实录。
func main() {
	configPath := flag.String("config", config.DefaultPath, "工作台 YAML 配置路径")
	localRelease := flag.Bool("local-release", false, "使用本地已解包的 test_data 发布版补齐七牛")
	flag.Parse()
	var input sampleRequest
	decoder := json.NewDecoder(io.LimitReader(os.Stdin, 16384))
	decoder.DisallowUnknownFields()
	if flag.NArg() != 0 || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		fmt.Fprintln(os.Stderr, "请执行 make testdata 或 pi-las testdata")
		os.Exit(2)
	}
	logger := logging.New(os.Stderr).With("process", "load-test-data", "import_id", domain.ID("imp_"))
	ctx := logging.WithLogger(context.Background(), logger)
	logger.InfoContext(ctx, "test_data.started")
	if err := run(ctx, *configPath, input, *localRelease); err != nil {
		logger.LogAttrs(ctx, slog.LevelError, "test_data.failed", logging.ErrorAttrs(err)...)
		var problem *domain.Error
		if errors.As(err, &problem) {
			fmt.Fprintln(os.Stderr, problem.Message)
		}
		os.Exit(1)
	}
	logger.InfoContext(ctx, "test_data.completed")
}

// chooseRoot 优先精确匹配配置，未指定时只允许唯一的启用录制根。
func chooseRoot(roots []storage.Location, bucket, prefix string) (storage.Location, error) {
	var matches []storage.Location
	for _, root := range roots {
		if (bucket == "" && prefix == "") || (root.Bucket == bucket && root.Prefix == prefix) {
			matches = append(matches, root)
		}
	}
	if len(matches) != 1 {
		return storage.Location{}, domain.Problem("NO_ALLOWED_ROUTE", "location", "请核对 .env 与平台管理中启用的七牛录制授权")
	}
	return matches[0], nil
}

// run 复用工作台配置、只读密钥和账户权限，凭证校验不签发网页会话。
func run(ctx context.Context, path string, input sampleRequest, localRelease bool) (err error) {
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
	profile, err := accounts.VerifyMember(ctx, strings.TrimSpace(input.Email), input.Password)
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
	root, err := chooseRoot(roots, input.Bucket, input.Prefix)
	if err != nil {
		return err
	}
	service := dataset.NewPublicRecordingService(accounts, objects)
	if err := ensureRelease(ctx, service, root, localRelease); err != nil {
		return err
	}
	catalog := sampleCatalog{
		accounts: accounts,
		database: database,
		datasets: dataset.NewDatasetService(store.NewDatasetRepository(database), objects, nil, nil),
	}
	var output bytes.Buffer
	if err := catalog.install(ctx, root, os.Stderr, &output); err != nil {
		return err
	}
	clips := []string{"clips/" + recordings[0].dir + "-clip/", "clips/" + recordings[2].dir + "-clip/"}
	files, err := service.ReplayFiles(ctx, root, clips)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Bindings json.RawMessage   `json:"bindings"`
		Clips    []string          `json:"clips"`
		Files    map[string][]byte `json:"files"`
	}{Bindings: output.Bytes(), Clips: clips, Files: files})
}
