// 本文件用真实网关路由和 PostgreSQL 验证登记、正式运行及恢复，外部调用显式替换。
package main_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/admin"
	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/router"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/contracts"
	"gorm.io/gorm"
)

// executionStorage 使用真实授权查询和线下 LeRobot 文件，不连接对象存储。
type executionStorage struct {
	grants    *store.KodoRepository
	source    *datasetStorage
	result    *datasetStorage
	failWrite atomic.Bool
}

// ListSource 收齐授权根下的全部测试对象。
func (s *executionStorage) ListSource(ctx context.Context, workspaceID string, location kodo.Location, max int) ([]kodo.Object, error) {
	if _, err := s.grants.RunSourceConnection(ctx, workspaceID, location); err != nil {
		return nil, err
	}
	storage := s.sourceFor(location)
	var objects []kodo.Object
	marker := ""
	for {
		page, next, err := storage.List(ctx, workspaceID, location, marker)
		if err != nil {
			return nil, err
		}
		objects = append(objects, page...)
		if len(objects) > max {
			return nil, errors.New("测试数据超过对象数上限")
		}
		if next == "" {
			return objects, nil
		}
		marker = next
	}
}

// ReadSource 在读取前核对真实授权，并使用固定对象修订读取。
func (s *executionStorage) ReadSource(ctx context.Context, workspaceID string, location kodo.Location, objects []kodo.Object, max int64) ([]kodo.RunFile, error) {
	if _, err := s.grants.RunSourceConnection(ctx, workspaceID, location); err != nil {
		return nil, err
	}
	return readExecutionFiles(ctx, workspaceID, location, objects, max, s.sourceFor(location))
}

// VerifySource 在外发前确认真实存储连接仍授权，且源对象没有变化。
func (s *executionStorage) VerifySource(ctx context.Context, workspaceID string, location kodo.Location, objects []kodo.Object) error {
	if _, err := s.grants.RunSourceConnection(ctx, workspaceID, location); err != nil {
		return err
	}
	for _, obj := range objects {
		if err := s.sourceFor(location).Verify(ctx, workspaceID, location, obj); err != nil {
			return err
		}
	}
	return nil
}

// WriteAttempt 仅向真实仓储授权的目标写入模拟对象。
func (s *executionStorage) WriteAttempt(ctx context.Context, workspaceID string, target kodo.Location, outputID, attempt string, files []kodo.RunFile) (kodo.Location, []kodo.Object, error) {
	if _, err := s.grants.RunTargetConnection(ctx, workspaceID, target); err != nil {
		return kodo.Location{}, nil, err
	}
	location, err := kodo.AttemptLocation(target, outputID, attempt)
	if err != nil {
		return kodo.Location{}, nil, err
	}
	objects := make([]kodo.Object, 0, len(files))
	for _, file := range files {
		obj, err := s.result.insertRunObject(location, file)
		if err != nil {
			return kodo.Location{}, nil, err
		}
		objects = append(objects, obj)
		if s.failWrite.Load() {
			return kodo.Location{}, nil, domain.Problem("STORAGE_UNAVAILABLE", "output", "模拟写入中断")
		}
	}
	return location, objects, nil
}

// ReadAttempt 重建原尝试目录且回读实际已写入对象。
func (s *executionStorage) ReadAttempt(ctx context.Context, workspaceID string, target kodo.Location, outputID, attempt string, objects []kodo.Object, max int64) ([]kodo.RunFile, error) {
	if _, err := s.grants.RunTargetConnection(ctx, workspaceID, target); err != nil {
		return nil, err
	}
	location, err := kodo.AttemptLocation(target, outputID, attempt)
	if err != nil {
		return nil, err
	}
	return readExecutionFiles(ctx, workspaceID, location, objects, max, s.result)
}

// sourceFor 将授权后的精确位置交给对应内存目录。
func (s *executionStorage) sourceFor(location kodo.Location) *datasetStorage {
	if location.ConnectionID == testResultRoot.ConnectionID {
		return s.result
	}
	return s.source
}

// insertRunObject 向已授权的尝试目录添加对象，保留修订以供恢复时回读。
func (s *datasetStorage) insertRunObject(location kodo.Location, file kodo.RunFile) (kodo.Object, error) {
	s.sourceMu.Lock()
	defer s.sourceMu.Unlock()
	key := location.Prefix + file.Path
	if _, exists := s.bodies[key]; exists {
		return kodo.Object{}, errors.New("测试存储不允许覆盖已有对象")
	}
	object := kodo.Object{Key: key, Hash: digest(string(file.Content)), Size: int64(len(file.Content)), PutTime: 1}
	s.bodies[key] = file.Content
	s.objects = append(s.objects, object)
	return object, nil
}

// readExecutionFiles 读取固定对象的相对文件正文，拒绝越界与超限。
func readExecutionFiles(ctx context.Context, workspaceID string, location kodo.Location, objects []kodo.Object, remaining int64, storage *datasetStorage) ([]kodo.RunFile, error) {
	files := make([]kodo.RunFile, 0, len(objects))
	for _, object := range objects {
		path, ok := strings.CutPrefix(object.Key, location.Prefix)
		if !ok || object.Size > remaining {
			return nil, errors.New("测试存储对象越界")
		}
		body, err := storage.ReadSmall(ctx, workspaceID, location, object, object.Size)
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(body))
		files = append(files, kodo.RunFile{Path: path, Content: body})
	}
	return files, nil
}

// executionFixture 保留路由和同一运行服务，允许测试精确触发后台领取。
type executionFixture struct {
	routes      http.Handler
	runs        *execution.Service
	repo        *store.ExecutionRepository
	datasets    *store.DatasetRepository
	data        *dataset.RunData
	db          *gorm.DB
	storage     *executionStorage
	operator    operator.Version
	input       dataset.Dataset
	target      dataset.Dataset
	admin       *http.Cookie
	invocations atomic.Int32
	mockOutput  *dataset.Bundle
	provider    *store.ModelConnectionRepository
}

// executionTestAccount 写入专用于运行测试的会话，避免依赖登录流程。
func executionTestAccount(t *testing.T, db *gorm.DB, id, role string) *http.Cookie {
	t.Helper()
	token := digest("execution-fixture/" + id)
	key := digest(token)
	expiry := time.Now().Add(time.Hour)
	user := entity.User{
		ID: id, Name: id, Email: id + "@example.test", Role: role,
		AuthKey: &key, AuthExpiresAt: &expiry, PasswordHash: []byte("unused"),
	}
	if err := db.WithContext(t.Context()).Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.SessionCookie, Value: token}
}

// newExecutionFixture 登记真实目录与未开放版本；对象存储和算子服务显式替换。
func newExecutionFixture(t *testing.T) *executionFixture {
	t.Helper()
	return newExecutionFixtureWithModel(t, nil)
}

// newExecutionFixtureWithModel 装配真实目录、运行和可替换模型传输。
func newExecutionFixtureWithModel(t *testing.T, client *http.Client, extra ...operator.DatasetOperator) *executionFixture {
	t.Helper()
	return newExecutionFixtureWithConnection(t, client, true, extra...)
}

// newExecutionFixtureWithConnection 可显式在未配置共享模型连接的工作台运行。
func newExecutionFixtureWithConnection(t *testing.T, client *http.Client, configureModel bool, extra ...operator.DatasetOperator) *executionFixture {
	t.Helper()
	ctx := t.Context()
	db := newMemberTestDatabase(t)
	f := &executionFixture{db: db, admin: executionTestAccount(t, db, "execution-admin", account.PlatformAdmin)}
	database := store.NewDatabase(db)
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	for _, grant := range []kodo.Connection{
		{WorkspaceID: domain.WorkspaceID, Location: datasetRoot},
		{WorkspaceID: domain.WorkspaceID, Location: testResultRoot, ResultOnly: true, UploadOrigin: "https://upload.example.test"},
	} {
		grant.AccessKey = "fixture-ak"
		grant.SecretKey = "fixture-sk"
		if err := grants.Save(ctx, grant, true); err != nil {
			t.Fatal(err)
		}
	}
	source := loadExecutionRecording(t, "../../../data/input/embodied-caption-demo")
	f.storage = &executionStorage{grants: grants, source: source, result: &datasetStorage{readRoot: &testResultRoot, bodies: map[string][]byte{}}}
	f.repo = store.NewExecutionRepository(database, grants)
	f.datasets = store.NewDatasetRepository(database)
	location := datasetRoot
	location.Prefix += "episodes/"
	target := testResultRoot
	target.Prefix += "target/"
	f.input = dataset.Dataset{ID: "ds_source", Name: "Source recording", Format: dataset.LeRobotV3, Source: dataset.SourceKodo, Location: location}
	f.target = dataset.Dataset{ID: "ds_target", Name: "Result location", Format: dataset.LeRobotV3, Source: dataset.SourceTarget, Location: target}
	for _, item := range []dataset.Dataset{f.input, f.target} {
		if err := f.datasets.InsertDataset(ctx, domain.WorkspaceID, item); err != nil {
			t.Fatal(err)
		}
	}
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	tokens := store.NewClientTokenRepository(database)
	f.provider, err = store.NewModelConnectionRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	implementation := embodiedcaption.NewExecutor(f.provider, client)
	definition := implementation.Definition()
	f.operator = definition.Public
	var registered operator.DatasetOperator = fixtureOperator{definition: definition, execute: f.testExecutor(t)}
	if client != nil {
		registered = implementation
	}
	catalog, err := operator.NewCatalog(store.NewOperatorVerificationRepository(f.provider), append([]operator.DatasetOperator{registered}, extra...)...)
	if err != nil {
		t.Fatal(err)
	}
	workflows := workflow.NewWorkflowService(store.NewWorkflowRepository(database), catalog)
	receipts := store.NewReceiptRepository(database)
	f.data = dataset.NewRunData(f.datasets, f.storage)
	targets := dataset.NewTargetService(f.datasets, grants)
	datasets := dataset.NewDatasetService(f.datasets, f.storage.source)
	f.runs = execution.NewService(f.repo, workflows, catalog, f.data, targets, accounts, tokens)
	f.routes = router.New(auth.NewClientAuthenticator(tokens), consoleOrigin, router.Handlers{
		Accounts:  handler.NewAccountHandler(accounts, true),
		Admin:     admin.NewService(accounts, grants, f.provider, nil),
		Operators: handler.NewOperatorHandler(catalog),
		Workflows: handler.NewWorkflowHandler(workflows, receipts),
		Runs:      handler.NewExecutionHandler(f.runs, receipts),
		Datasets:  handler.NewDatasetHandler(datasets, targets, receipts),
	})
	if configureModel {
		f.saveModelConnection(t, "fixture-key")
	}
	return f
}

// fixtureOperator 替换模型调用，但复用生产版本声明和运行计划。
type fixtureOperator struct {
	definition operator.Definition
	// execute 检查固定计划并产生用例指定的整包结果。
	execute func(context.Context, operator.Call) (dataset.Bundle, error)
}

// Definition 返回夹具发布的精确版本。
func (f fixtureOperator) Definition() operator.Definition {
	return f.definition
}

// ExecuteOperator 使用被测运行服务传递的调用上下文处理夹具数据。
func (f fixtureOperator) ExecuteOperator(ctx context.Context, call operator.Call) (dataset.Bundle, error) {
	return f.execute(ctx, call)
}

// testExecutor 验证完整输入及固定公开版本，并原样返回 LeRobot 目录。
func (f *executionFixture) testExecutor(t *testing.T) func(context.Context, operator.Call) (dataset.Bundle, error) {
	t.Helper()
	return func(ctx context.Context, call operator.Call) (dataset.Bundle, error) {
		if call.OperatorID != f.operator.ID || call.Version != f.operator.Version || call.Config.ConnectionRevision == "" || len(call.Snapshot.Members) < 2 || len(call.Input.Files) != len(f.storage.source.objects) {
			t.Fatal("算子必须接收整个固定数据集和精确绑定")
		}
		if err := call.BeforeDispatch(ctx, nil); err != nil {
			return dataset.Bundle{}, err
		}
		f.invocations.Add(1)
		if f.mockOutput != nil {
			return *f.mockOutput, nil
		}
		return call.Input, nil
	}
}

// TestRegisteredOperatorUsesSharedRunFlow 验证另一算子及其多个版本无需修改路由或运行器。
func TestRegisteredOperatorUsesSharedRunFlow(t *testing.T) {
	var invoked []string
	extra := make([]operator.DatasetOperator, 0, 2)
	for _, number := range []string{"v1", "v2"} {
		extra = append(extra, fixtureOperator{
			definition: operator.Definition{Dependency: operator.ModelConnection, Public: operator.Version{
				ID: "recording-check", Version: number, Name: "录制检查",
				Inputs:       map[string]operator.Port{"input": operator.DatasetPort()},
				Outputs:      map[string]operator.Port{"output": operator.DatasetPort()},
				ExternalData: "模拟外发检查。",
				Parameters: map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": map[string]any{"strict": map[string]any{"type": "boolean"}},
				},
			}},
			execute: func(ctx context.Context, call operator.Call) (dataset.Bundle, error) {
				var values struct{ Strict bool }
				if err := json.Unmarshal(call.Config.Parameters, &values); err != nil || !values.Strict || call.Version != number {
					t.Fatal("必须传入指定版本及通过校验的参数", err)
				}
				if err := call.BeforeDispatch(ctx, nil); err != nil {
					return dataset.Bundle{}, err
				}
				invoked = append(invoked, number)
				return call.Input, nil
			},
		})
	}
	f := newExecutionFixtureWithModel(t, nil, extra...)
	gallery := accountCall(f.routes, http.MethodGet, "/internal/operators", f.admin, "", "")
	var directory struct{ Items []operator.Version }
	if err := json.Unmarshal(gallery.Body.Bytes(), &directory); err != nil || len(directory.Items) != 2 ||
		directory.Items[1].ID != "recording-check" || directory.Items[1].Version != "v2" {
		t.Fatal("广场只应列出每个算子的最新注册版本", err)
	}
	path := "/internal/admin/operators/recording-check/versions/v1/runs"
	body := testExecutionJSON(map[string]any{
		"dataset_id": f.input.ID, "result_connection_id": testResultRoot.ConnectionID,
		"confirm_external": true, "parameters": map[string]any{"strict": true},
	})
	run := decodeExecution(t, keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "second-operator", body), http.StatusAccepted)
	f.process(t)
	result := decodeExecution(t, accountCall(f.routes, http.MethodGet, path+"/"+run.ID, f.admin, "", ""), http.StatusOK)
	if result.Status != execution.Succeeded || len(invoked) != 1 || invoked[0] != "v1" {
		t.Fatal("必须只执行固定旧版本并保存测试结果", result.Status, invoked)
	}
	for _, number := range []string{"v1", "v2"} {
		_, ready, err := store.NewOperatorVerificationRepository(f.provider).State(t.Context(), domain.WorkspaceID, "recording-check", number, operator.ModelConnection)
		if err != nil || ready != (number == "v1") {
			t.Fatal("测试只应启用执行过的版本", number, err)
		}
	}
}

// TestUnregisteredOperatorRejectsSubmission 验证未知版本在受理前拒绝且不留下运行。
func TestUnregisteredOperatorRejectsSubmission(t *testing.T) {
	f := newExecutionFixture(t)
	path := "/internal/admin/operators/" + f.operator.ID + "/versions/unregistered/runs"
	response := keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "no-executor", f.testBody())
	requireStatus(t, response, http.StatusNotFound)
	var count int64
	err := f.db.WithContext(t.Context()).Model(&entity.ExecutionRun{}).Where("workspace_id = ?", domain.WorkspaceID).Count(&count).Error
	if err != nil || count != 0 {
		t.Fatalf("拒绝请求不应产生运行：count=%d err=%v", count, err)
	}
}

// TestCaptionTestRejectsInvalidDataset 验证缺少必需文件的结果不能通过独立测试。
func TestCaptionTestRejectsInvalidDataset(t *testing.T) {
	f := newExecutionFixture(t)
	f.mockOutput = &dataset.Bundle{Files: []dataset.BundleFile{{Path: "notes.txt", Content: []byte("not a dataset")}}}
	path := "/internal/admin" + f.operatorPath()
	run := decodeExecution(t, keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "bad-output", f.testBody()), http.StatusAccepted)
	f.process(t)
	result := decodeExecution(t, accountCall(f.routes, http.MethodGet, path+"/"+run.ID, f.admin, "", ""), http.StatusOK)
	assertExecutionFailure(t, result, "INVALID_INPUT")
	if f.invocations.Load() != 1 {
		t.Fatal("必须检查一次完整输入")
	}
	items, err := f.datasets.Datasets(t.Context(), domain.WorkspaceID, "", dataset.LeRobotV3)
	if err != nil || len(items) != 2 {
		t.Fatal("缺少必需文件的结果不能进入共享目录", err)
	}
	_, ready, err := store.NewOperatorVerificationRepository(f.provider).State(t.Context(), domain.WorkspaceID, embodiedcaption.ID, embodiedcaption.Version, operator.ModelConnection)
	if err != nil || ready {
		t.Fatal("失败的测试不能启用算子", err)
	}
}

// operatorPath 返回客户入口使用的精确版本路径。
func (f *executionFixture) operatorPath() string {
	return "/operators/" + f.operator.ID + "/versions/" + f.operator.Version + "/runs"
}

// testBody 为管理员测试选择隔离结果保存区并确认外发。
func (f *executionFixture) testBody() string {
	return testExecutionJSON(map[string]any{
		"dataset_id": f.input.ID, "result_connection_id": testResultRoot.ConnectionID, "confirm_external": true,
	})
}

// saveModelConnection 通过真实管理接口保存或轮换测试连接。
func (f *executionFixture) saveModelConnection(t *testing.T, key string) {
	t.Helper()
	body := testExecutionJSON(map[string]string{"base_url": "https://seed.example.test/v1", "api_key": key})
	result := keyedConsoleRequest(f.routes, http.MethodPut, "/internal/admin/model-connection", f.admin, consoleOrigin, "provider", body)
	requireStatus(t, result, http.StatusOK)
	if strings.Contains(result.Body.String(), key) || strings.Contains(result.Body.String(), "api_key") {
		t.Fatal("设置响应不应返回 API Key")
	}
}

// runBody 构造正式运行及普通算子测试的真实输入引用。
func (f *executionFixture) runBody() string {
	return testExecutionJSON(execution.Input{DatasetID: f.input.ID, TargetDatasetID: f.target.ID, ConfirmExternal: true})
}

// testExecutionJSON 序列化只含基础字段的已知测试值。
func testExecutionJSON(value any) string {
	body, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(body)
}

// decodeExecution 同时检查真实路由状态及运行编号。
func decodeExecution(t *testing.T, response *httptest.ResponseRecorder, status int) execution.View {
	t.Helper()
	requireStatus(t, response, status)
	var view execution.View
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil || view.ID == "" {
		t.Fatalf("运行回执无效：%v", err)
	}
	return view
}

// activate 只通过独立测试开放版本，并确认测试结果没有进入共享数据集。
func (f *executionFixture) activate(t *testing.T) {
	t.Helper()
	path := "/internal/admin" + f.operatorPath()
	requireStatus(t, call(f.routes, http.MethodPost, path, consoleToken, consoleOrigin, "member", f.testBody()), http.StatusForbidden)
	test := decodeExecution(t, keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "test", f.testBody()), http.StatusAccepted)
	f.process(t)
	result := decodeExecution(t, accountCall(f.routes, http.MethodGet, path+"/"+test.ID, f.admin, "", ""), http.StatusOK)
	if result.Status != execution.Succeeded || result.Output == nil {
		t.Fatalf("独立测试未通过：%+v", result.Failure)
	}
	if _, err := f.datasets.Dataset(t.Context(), domain.WorkspaceID, result.Output.DatasetID); err == nil {
		t.Fatal("独立测试数据不能进入正式列表")
	}
}

// process 以同一个租约执行器处理下一项持久化运行。
func (f *executionFixture) process(t *testing.T) {
	t.Helper()
	if err := f.runs.ProcessNext(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// publishWorkflow 从控制台实际保存两步链并发布精确版本。
func (f *executionFixture) publishWorkflow(t *testing.T) string {
	t.Helper()
	return f.publishExecutionGraph(t, workflow.Graph{Nodes: []workflow.Node{
		{ID: "source", OperatorID: operator.Read, Version: operator.DatasetNodeVersion},
		{ID: "first", OperatorID: f.operator.ID, Version: f.operator.Version},
		{ID: "second", OperatorID: f.operator.ID, Version: f.operator.Version},
	}, Edges: []workflow.Edge{{From: "source.output", To: "first.input"}, {From: "first.output", To: "second.input"}}})
}

// publishExecutionGraph 保存并发布指定的算子链。
func (f *executionFixture) publishExecutionGraph(t *testing.T, graph workflow.Graph) string {
	t.Helper()
	create := call(f.routes, http.MethodPost, "/internal/workflows", consoleToken, consoleOrigin, "wf", testExecutionJSON(map[string]string{"name": "Execution chain"}))
	requireStatus(t, create, http.StatusCreated)
	var draft workflow.Draft
	if err := json.Unmarshal(create.Body.Bytes(), &draft); err != nil || draft.ID == "" {
		t.Fatal("未创建工作流", err)
	}
	path := "/internal/workflows/" + draft.ID

	save := call(f.routes, http.MethodPut, path+"/draft", consoleToken, consoleOrigin, "draft", testExecutionJSON(map[string]any{"revision": draft.Revision, "graph": graph}))
	requireStatus(t, save, http.StatusOK)
	if err := json.Unmarshal(save.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	publish := call(f.routes, http.MethodPost, path+"/versions", consoleToken, consoleOrigin, "pub", testExecutionJSON(map[string]int{"revision": draft.Revision}))
	requireStatus(t, publish, http.StatusCreated)
	return draft.ID
}

// TestDatasetExecutionAPI 覆盖独立测试、同一 Key 的两个入口、完整链和可复用结果。
func TestDatasetExecutionAPI(t *testing.T) {
	f := newExecutionFixture(t)
	path := "/v1" + f.operatorPath()
	requireStatus(t, call(f.routes, http.MethodPost, path, otherToken, "", "outside-workspace", f.runBody()), http.StatusUnauthorized)
	requireStatus(t, call(f.routes, http.MethodPost, path, publicToken, "", "before", f.runBody()), http.StatusBadRequest)
	f.activate(t)
	responses := parallelCalls(4, func(int) *httptest.ResponseRecorder {
		return call(f.routes, http.MethodPost, path, publicToken, "", "same", f.runBody())
	})
	first := decodeExecution(t, responses[0], http.StatusAccepted)
	for _, response := range responses[1:] {
		if decodeExecution(t, response, http.StatusAccepted).ID != first.ID {
			t.Fatal("并发同键产生了多个运行")
		}
	}
	verifyExecutionContract(t, http.MethodPost, "/v1/operators/{operator_id}/versions/{operator_version}/runs", responses[0])
	requireStatus(t, call(f.routes, http.MethodPost, path, publicToken, "", "same", strings.Replace(f.runBody(), f.input.ID, "ds_other", 1)), http.StatusConflict)
	f.process(t)
	polled := call(f.routes, http.MethodGet, "/v1/runs/"+first.ID, publicToken, "", "", "")
	result := decodeExecution(t, polled, http.StatusOK)
	verifyExecutionContract(t, http.MethodGet, "/v1/runs/{run_id}", polled)
	if result.Status != execution.Succeeded || result.Output == nil || result.Output.EpisodeCount < 2 {
		t.Fatalf("正式运行未发布完整数据集：%+v", result.Failure)
	}
	id := f.publishWorkflow(t)
	request := execution.Input{WorkflowVersion: 1, DatasetID: result.Output.DatasetID, TargetDatasetID: f.target.ID, ConfirmExternal: true}
	path = "/v1/workflows/" + id + "/runs"
	pending := call(f.routes, http.MethodPost, path, publicToken, "", "same", testExecutionJSON(request))
	workflowRun := decodeExecution(t, pending, http.StatusAccepted)
	if workflowRun.SnapshotID != result.Output.SnapshotID {
		t.Fatal("下游应复用发布时的固定快照")
	}
	verifyExecutionContract(t, http.MethodPost, "/v1/workflows/{workflow_id}/runs", pending)
	f.process(t)
	result = decodeExecution(t, call(f.routes, http.MethodGet, "/v1/runs/"+workflowRun.ID, publicToken, "", "", ""), http.StatusOK)
	if result.Status != execution.Succeeded || result.Output == nil || len(result.Steps) != 2 || f.invocations.Load() != 4 {
		t.Fatalf("工作流没有按两步链处理已发布结果：%+v", result.Failure)
	}
	if _, err := f.datasets.Dataset(t.Context(), domain.WorkspaceID, result.Output.DatasetID); err != nil {
		t.Fatal("最后一份产物必须成功登记", err)
	}
	item, err := f.datasets.Dataset(t.Context(), domain.WorkspaceID, request.DatasetID)
	if err != nil {
		t.Fatal(err)
	}
	// 已发布目录里的对象即使被覆盖，也不能通过重新列举变成新的输入修订。
	ctx := t.Context()
	objects, err := f.datasets.Snapshot(ctx, domain.WorkspaceID, workflowRun.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	key := objects.Objects[0].Key
	f.storage.result.sourceMu.Lock()
	for index, obj := range f.storage.result.objects {
		if obj.Key == key {
			f.storage.result.objects[index].Hash = "replaced"
			break
		}
	}
	f.storage.result.sourceMu.Unlock()
	request.DatasetID = item.ID
	requireStatus(t, call(f.routes, http.MethodPost, path, publicToken, "", "changed-output", testExecutionJSON(request)), http.StatusConflict)
}

// consoleRunBody 只提交输入和结果区标识，没有客户端指定的目标数据集。
func (f *executionFixture) consoleRunBody(datasetID, connectionID string) string {
	return testExecutionJSON(map[string]any{
		"workflow_version": 1, "dataset_id": datasetID,
		"result_connection_id": connectionID, "confirm_external": true,
	})
}

// TestConsoleRunAllocatesTarget 验证受理时授权、并发回执、独立写入路径和发布结果复用。
func TestConsoleRunAllocatesTarget(t *testing.T) {
	ctx := t.Context()
	f := newExecutionFixture(t)
	f.activate(t)
	workflowID := f.publishWorkflow(t)
	path := "/internal/workflows/" + workflowID + "/runs"
	post := func(key, body string) *httptest.ResponseRecorder {
		return call(f.routes, http.MethodPost, path, consoleToken, consoleOrigin, key, body)
	}
	body := f.consoleRunBody(f.input.ID, testResultRoot.ConnectionID)
	requireStatus(t, post("bad-source", f.consoleRunBody(f.input.ID, datasetRoot.ConnectionID)), http.StatusForbidden)
	requireStatus(t, post("old-form", f.runBody()), http.StatusBadRequest)
	publicPath := "/v1/workflows/" + workflowID + "/runs"
	requireStatus(t, call(f.routes, http.MethodPost, publicPath, publicToken, "", "internal-form", body), http.StatusBadRequest)

	responses := parallelCalls(4, func(int) *httptest.ResponseRecorder { return post("same-console", body) })
	first := decodeExecution(t, responses[0], http.StatusAccepted)
	for _, response := range responses[1:] {
		if decodeExecution(t, response, http.StatusAccepted).ID != first.ID {
			t.Fatal("并发重放只能分配一个运行及结果目标")
		}
	}
	var targets []entity.Dataset
	if err := f.db.WithContext(ctx).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, dataset.RunTargetIDPrefix+first.ID).Find(&targets).Error; err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].ConnectionID != testResultRoot.ConnectionID || !strings.HasPrefix(targets[0].Prefix, testResultRoot.Prefix) {
		t.Fatal("目标必须只分配一次，并位于所选结果区")
	}
	items, err := f.datasets.Datasets(ctx, domain.WorkspaceID, "", dataset.LeRobotV3)
	if err != nil || len(items) != 2 {
		t.Fatal("内部预留目标不可出现在工作台目录或算子测试选择器", err)
	}
	targetPath := consoleDatasets + "/" + targets[0].ID
	requireStatus(t, call(f.routes, http.MethodGet, targetPath, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(f.routes, http.MethodPatch, targetPath, consoleToken, consoleOrigin, "rename-target", testExecutionJSON(dataset.Metadata{Name: "修改内部目标"})), http.StatusNotFound)
	requireStatus(t, call(f.routes, http.MethodDelete, targetPath, consoleToken, consoleOrigin, "delete-target", ""), http.StatusNotFound)
	explicit := execution.Input{WorkflowVersion: 1, DatasetID: f.input.ID, TargetDatasetID: targets[0].ID, ConfirmExternal: true}
	requireStatus(t, call(f.routes, http.MethodPost, publicPath, publicToken, "", "internal-id", testExecutionJSON(explicit)), http.StatusBadRequest)

	f.process(t)
	poll := func(run execution.View) execution.View {
		return decodeExecution(t, call(f.routes, http.MethodGet, path+"/"+run.ID, consoleToken, "", "", ""), http.StatusOK)
	}
	result := poll(first)
	if result.Status != execution.Succeeded || result.Output == nil || len(result.Steps) != 2 {
		t.Fatalf("控制台未发布完整结果：%+v", result.Failure)
	}
	output, err := f.datasets.Dataset(ctx, domain.WorkspaceID, result.Output.DatasetID)
	if err != nil || !output.PublishedResult || !strings.HasPrefix(output.Location.Prefix, targets[0].Prefix+kodo.RunDirectory) {
		t.Fatal("必须发布原目标下已校验的精确目录", err)
	}
	reused := decodeExecution(t, post("reuse", f.consoleRunBody(output.ID, testResultRoot.ConnectionID)), http.StatusAccepted)
	if reused.SnapshotID != result.Output.SnapshotID {
		t.Fatal("控制台下游应复用正式发布的固定快照")
	}
	if err := f.storage.grants.UpdateStatus(ctx, domain.WorkspaceID, testResultRoot.ConnectionID, true); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, post("disabled", body), http.StatusForbidden)
	f.process(t)
	assertExecutionFailure(t, poll(reused), "NO_ALLOWED_ROUTE")
	if f.invocations.Load() != 3 {
		t.Fatal("结果区停用后不应继续调用算子")
	}
}

// verifyExecutionContract 使用客户 OpenAPI 校验真实运行响应。
func verifyExecutionContract(t *testing.T, method, path string, response *httptest.ResponseRecorder) {
	t.Helper()
	schema, err := contracts.PublicResponse(method, path, response.Code)
	if err != nil {
		t.Fatal(err)
	}
	var body any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(body); err != nil {
		t.Fatal(err)
	}
}

// TestDatasetExecutionRecovery 验证派发结果不明、目标失败与授权撤销均不会发布或再次派发。
func TestDatasetExecutionRecovery(t *testing.T) {
	ctx := t.Context()
	f := newExecutionFixture(t)
	f.activate(t)
	path := "/v1" + f.operatorPath()
	submit := func(key string) execution.View {
		return decodeExecution(t, call(f.routes, http.MethodPost, path, publicToken, "", key, f.runBody()), http.StatusAccepted)
	}
	poll := func(view execution.View) execution.View {
		return decodeExecution(t, call(f.routes, http.MethodGet, "/v1/runs/"+view.ID, publicToken, "", "", ""), http.StatusOK)
	}
	expired := submit("crash")
	claimed, err := f.repo.Claim(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.ID != expired.ID {
		t.Fatal("未能领取待模拟的运行", err)
	}
	if err := f.repo.MoveStep(ctx, *claimed, 0, execution.Queued, execution.Running, nil); err != nil {
		t.Fatal(err)
	}
	steps, err := f.repo.Steps(ctx, *claimed)
	if err != nil || len(steps) != 1 {
		t.Fatal("未找到固定派发计划", err)
	}
	var config operator.InvocationConfig
	if err := json.Unmarshal(steps[0].Config, &config); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.MarkDispatch(ctx, *claimed, 0, config.ConnectionRevision, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.db.WithContext(ctx).Model(&entity.ExecutionRun{}).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, expired.ID).Update("lease_until", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	f.process(t)
	assertExecutionFailure(t, poll(expired), "MODEL_RESULT_UNKNOWN")
	if f.invocations.Load() != 1 {
		t.Fatal("恢复不得再次发送结果不明的请求")
	}
	sourceRevoked := submit("source-revoked")
	if err := f.storage.grants.UpdateStatus(ctx, domain.WorkspaceID, datasetRoot.ConnectionID, true); err != nil {
		t.Fatal(err)
	}
	f.process(t)
	assertExecutionFailure(t, poll(sourceRevoked), "NO_ALLOWED_ROUTE")
	if err := f.storage.grants.UpdateStatus(ctx, domain.WorkspaceID, datasetRoot.ConnectionID, false); err != nil {
		t.Fatal(err)
	}
	targetRevoked := submit("target-revoked")
	if err := f.storage.grants.UpdateStatus(ctx, domain.WorkspaceID, testResultRoot.ConnectionID, true); err != nil {
		t.Fatal(err)
	}
	f.process(t)
	assertExecutionFailure(t, poll(targetRevoked), "NO_ALLOWED_ROUTE")
	if err := f.storage.grants.UpdateStatus(ctx, domain.WorkspaceID, testResultRoot.ConnectionID, false); err != nil {
		t.Fatal(err)
	}
	partial := submit("partial")
	f.storage.failWrite.Store(true)
	f.process(t)
	assertExecutionFailure(t, poll(partial), "STORAGE_UNAVAILABLE")
	pending := submit("revoked")
	if err := store.NewClientTokenRepository(store.NewDatabase(f.db)).Revoke(ctx, domain.WorkspaceID, "client"); err != nil {
		t.Fatal(err)
	}
	f.process(t)
	requireStatus(t, call(f.routes, http.MethodGet, "/v1/runs/"+pending.ID, publicToken, "", "", ""), http.StatusUnauthorized)
	var row entity.ExecutionRun
	if err := f.db.WithContext(ctx).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, pending.ID).Take(&row).Error; err != nil || row.Status != execution.Failed || len(row.Output) != 0 {
		t.Fatal("撤销后不应发送或发布结果", err)
	}
	if f.invocations.Load() != 2 {
		t.Fatal("只有独立测试和写回失败的运行应被调用")
	}
	items, err := f.datasets.Datasets(ctx, domain.WorkspaceID, "", dataset.LeRobotV3)
	if err != nil || len(items) != 2 {
		t.Fatal("失败结果不应进入数据集列表", err)
	}
}

// TestDatasetExecutionResumesCompletedStep 在两步之间模拟进程退出；恢复只执行尚未派发的第二步。
func TestDatasetExecutionResumesCompletedStep(t *testing.T) {
	f := newExecutionFixture(t)
	f.activate(t)
	workflowID := f.publishWorkflow(t)
	path := "/internal/workflows/" + workflowID + "/runs"
	pending := call(f.routes, http.MethodPost, path, consoleToken, consoleOrigin, "resume", f.consoleRunBody(f.input.ID, testResultRoot.ConnectionID))
	view := decodeExecution(t, pending, http.StatusAccepted)
	ctx := t.Context()
	claimed, err := f.repo.Claim(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.LeaseToken == nil || claimed.ID != view.ID {
		t.Fatal("未能领取待恢复的工作流", err)
	}
	member := auth.WithIdentity(ctx, auth.Identity{Kind: auth.ConsoleSession, Subject: claimed.CreatedBy, WorkspaceID: domain.WorkspaceID})
	_, bundle, err := f.data.ReadSnapshot(member, claimed.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	var target dataset.TargetPin
	if err := json.Unmarshal(claimed.Target, &target); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.MoveStep(ctx, *claimed, 0, execution.Queued, execution.Running, nil); err != nil {
		t.Fatal(err)
	}
	stage, err := f.data.Write(member, target, domain.ID("out_"), *claimed.LeaseToken, bundle)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := json.RawMessage(testExecutionJSON(stage))
	var restored dataset.RunOutput
	if err := json.Unmarshal(checkpoint, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Snapshot.Location != (kodo.Location{}) {
		t.Fatal("快照 JSON 不应公开位置")
	}
	pinned, recovered, err := f.data.ReadStaged(member, restored)
	if err != nil || pinned.Location != stage.Dataset.Location || len(recovered.Files) != len(bundle.Files) {
		t.Fatal("节点恢复必须回读原尝试并还原快照位置", err)
	}
	if _, err := dataset.NewBundleEvidenceReader(member, pinned, recovered); err != nil {
		t.Fatal("回读的快照和数据包应可用于下一步模型证据", err)
	}
	restored.Snapshot.Location = target.Location
	if _, _, err := f.data.ReadStaged(member, restored); err == nil {
		t.Fatal("阶段快照位置与原尝试不符时应拒绝恢复")
	}
	if err := f.repo.MoveStep(ctx, *claimed, 0, execution.Running, execution.Succeeded, checkpoint); err != nil {
		t.Fatal(err)
	}
	if err := f.db.WithContext(ctx).Model(&entity.ExecutionRun{}).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, view.ID).Update("lease_until", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	f.process(t)
	result := decodeExecution(t, call(f.routes, http.MethodGet, path+"/"+view.ID, consoleToken, "", "", ""), http.StatusOK)
	if result.Status != execution.Succeeded || len(result.Steps) != 2 || result.Steps[0].Status != execution.Succeeded || result.Steps[1].Status != execution.Succeeded || f.invocations.Load() != 2 {
		t.Fatalf("恢复时应保留首步且只调用第二步：%+v", result.Failure)
	}
	if _, err := f.datasets.Dataset(ctx, domain.WorkspaceID, stage.Dataset.ID); err == nil {
		t.Fatal("复用的中间阶段不应发布")
	}
}

// assertExecutionFailure 确认失败状态不泄露任何未发布的数据集。
func assertExecutionFailure(t *testing.T, view execution.View, code string) {
	t.Helper()
	if view.Status != execution.Failed || view.Output != nil || view.Failure == nil || view.Failure.Code != code {
		t.Fatalf("运行应以 %s 失败；实际状态 %s，错误 %+v", code, view.Status, view.Failure)
	}
}
