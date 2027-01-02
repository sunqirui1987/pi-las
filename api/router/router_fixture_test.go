// 本文件为路由外部测试装配真实路由与临时测试 schema。
package router_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/router"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/capture"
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
	"github.com/sunqirui1987/pi-las/api/testutil/greeting"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
	"gorm.io/gorm"
)

const (
	greetingTask  = greeting.ID
	consoleOrigin = "https://console.example.test"
	testKodoKey   = "0123456789abcdef0123456789abcdef"
)

var (
	publicToken  = fixtureClientJWT("client")
	otherToken   = fixtureClientJWT("other")
	consoleToken = fixtureAuthKey("alpha")
)

func fixtureClientJWT(id string) string { return fixtureJWT(id, auth.ClientAudience) }

// fixtureAuthKey 只供隔离测试库预置账号登录，测试签名密钥与生产实例无关。
func fixtureAuthKey(id string) string {
	return fixtureJWT(id, auth.ConsoleAudience)
}

func fixtureJWT(id, audience string) string {
	token, err := auth.NewJWT([32]byte([]byte(testKodoKey)), audience).Issue(id, time.Now().Add(time.Hour))
	if err != nil {
		panic(err)
	}
	return token
}

// newMemberTestDatabase 开启独立测试库，供路由测试核对数据库中的历史引用。
func newMemberTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	key := digest(consoleToken)
	expires := time.Now().Add(time.Hour)
	users := []entity.User{
		{ID: "alpha", Email: "alpha@example.test", Name: "Alpha", Role: account.Member, PasswordHash: []byte("not-used")},
		{ID: "beta", Email: "beta@example.test", Name: "Beta", Role: account.Member, PasswordHash: []byte("not-used")},
	}
	if err := db.WithContext(t.Context()).Create(&users).Error; err != nil {
		t.Fatal("无法创建测试账号")
	}
	if err := db.Create(&entity.AuthKey{UserID: "alpha", Digest: key, ExpiresAt: expires}).Error; err != nil {
		t.Fatal(err)
	}
	seedTokens(t, db)
	return db
}

// seedTokens 写入固定测试凭证的摘要，生产环境由用户自行签发。
func seedTokens(t *testing.T, db *gorm.DB) {
	t.Helper()
	tokens := []entity.ClientToken{
		{ID: "client", Name: "Client", ExpiresAt: time.Now().Add(time.Hour), Digest: digest(publicToken), WorkspaceID: domain.WorkspaceID},
		{ID: "other", Name: "Other", ExpiresAt: time.Now().Add(time.Hour), Digest: digest(otherToken), WorkspaceID: "beta"},
	}
	if err := db.WithContext(t.Context()).Create(&tokens).Error; err != nil {
		t.Fatal("无法登记测试令牌")
	}
}

// assembleTestRoutes 针对已迁移的数据库装配业务路由，不预置账号。
func assembleTestRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage) http.Handler {
	t.Helper()
	routes, _ := assembleTaskRoutes(t, db, objects)
	return routes
}

// assembleTaskRoutes 允许测试控制任务领取和恢复，且只通过实际路由受理和读取。
func assembleTaskRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage, extras ...operator.Registration) (http.Handler, *taskqueue.Pool) {
	t.Helper()
	return assembleVideoTaskRoutes(t, db, objects, modelconnection.NewHTTPClient(), net.DefaultResolver, extras...)
}

// assembleVideoTaskRoutes 注入显式模型传输和媒体解析器。
func assembleVideoTaskRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage, client *http.Client, resolver modelconnection.VideoResolver, extras ...operator.Registration) (http.Handler, *taskqueue.Pool) {
	t.Helper()
	return assembleRoutesWithWorkflows(t, db, objects, client, resolver, 1, extras...)
}

// assembleRoutesWithWorkflows 装配与网关一致的工作流路由和共享执行池。
func assembleRoutesWithWorkflows(t *testing.T, db *gorm.DB, objects dataset.Storage, client *http.Client, resolver modelconnection.VideoResolver, concurrency int, extras ...operator.Registration) (http.Handler, *taskqueue.Pool) {
	t.Helper()
	// 仅向临时工作台登记本地夹具，生产发布清单不包含测试算子。
	extras = append(extras, operator.Registration{
		Definition:     greeting.Definition(),
		Implementation: greeting.NewTask(),
	})
	return assemblePublishedRoutes(t, db, objects, client, resolver, concurrency, extras...)
}

// assemblePublishedRoutes 按调用方指定的发布清单装配，可单独验收不含测试算子的生产目录。
func assemblePublishedRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage, client *http.Client, resolver modelconnection.VideoResolver, concurrency int, extras ...operator.Registration) (http.Handler, *taskqueue.Pool) {
	t.Helper()
	routes, pool, _ := assembleBatchRoutes(t, db, objects, client, resolver, concurrency, extras...)
	return routes, pool
}

// assembleBatchRoutes 允许在检查点之间重建网关，模拟分区租约接管。
func assembleBatchRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage, client *http.Client, resolver modelconnection.VideoResolver, concurrency int, extras ...operator.Registration) (http.Handler, *taskqueue.Pool, *datasetbatch.Service) {
	t.Helper()
	database := store.NewDatabase(db)
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	if objects == nil {
		objects = kodo.NewClient(grants)
	}
	tokens := store.NewClientTokenRepository(database)
	tokenService, err := admin.NewClientTokenService(tokens, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	authenticator := auth.NewClientAuthenticator(tokens, [32]byte([]byte(testKodoKey)))
	provider, err := store.NewModelConnectionRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	lake, err := store.NewLASConnectionRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	videoModel := chatcompletions.NewVideoModel(provider, client)
	registry := store.NewOperatorRegistry(database)
	for _, extra := range extras {
		if _, err := registry.Register(t.Context(), domain.WorkspaceID, extra.Definition.ID); err != nil {
			t.Fatal(err)
		}
	}
	lakeClient := las.NewClient(lake, client, resolver)
	publishedTasks := builtin.Tasks(videoModel, resolver, lakeClient)
	catalog, err := operator.NewTaskCatalog(registry, append(publishedTasks, extras...)...)
	if err != nil {
		t.Fatal(err)
	}
	receipts := store.NewReceiptRepository(database)
	captures := store.NewCaptureRepository(database)
	repository := store.NewDatasetRepository(database)
	// 模拟录制和发布根共享夹具生命周期，真实存储继续通过七牛适配器访问。
	writer, ok := objects.(dataset.ResultWriter)
	if !ok {
		if source, simulated := objects.(interface {
			// resultStorage 返回模拟七牛结果根。
			resultStorage() *deliveryBucket
		}); simulated {
			writer = source.resultStorage()
		} else {
			writer = kodo.NewResultWriter(grants)
		}
	}
	recordings := capture.NewService(captures, writer, tokens, 0)
	datasets := dataset.NewDatasetService(repository, objects, writer, recordings)
	datasetHandler := handler.NewDatasetHandler(datasets, receipts)
	accounts := account.NewLoginService(store.NewAccountRepository(database), [32]byte([]byte(testKodoKey)))
	connections := admin.NewConnectionService(grants, provider, lake, testKodoRegions{})
	taskRepo := store.NewOperatorTaskRepository(database)
	tasks := operatortask.NewTaskService(catalog, store.NewOperatorBindingRepository(provider, lake), taskRepo, accounts, tokens, datasets)
	published, err := catalog.PublishedDefinitions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := worknode.NewService(tasks, published)
	if err != nil {
		t.Fatal(err)
	}
	runRepo := store.NewWorkflowRunRepository(database)
	flows := workflow.NewService(db, nodes, runRepo)
	runs := flowrun.NewService(flows, datasets, accounts, runRepo, nodes)
	batches := datasetbatch.NewService(store.NewBatchRepository(database), datasets, flows, runs, accounts)
	workflowHandler := handler.NewWorkflowHandler(flows, nodes, runs, receipts)
	pool := taskqueue.NewPool(store.NewTaskQueueRepository(database), tasks, runs, concurrency)
	return router.New(authenticator, consoleOrigin, router.Handlers{
		Connections:   handler.NewConnectionHandler(connections),
		Tokens:        handler.NewClientTokenHandler(tokenService),
		Accounts:      handler.NewAccountHandler(accounts),
		OperatorTasks: handler.NewOperatorTaskHandler(tasks, receipts),
		TaskCenter:    handler.NewTaskCenterHandler(taskcenter.NewService(store.NewTaskCenterRepository(database), catalog), receipts),
		Datasets:      datasetHandler,
		Training:      handler.NewTrainingHandler(training.NewTrainingService(store.NewTrainingRepository(database), datasets, accounts, tokens, writer), receipts),
		Batches:       handler.NewBatchHandler(batches, receipts),
		Captures:      handler.NewCaptureHandler(recordings, datasets, receipts),
		Workflows:     workflowHandler,
	}), pool, batches
}

// testKodoRegions 模拟 UC 发现，不连接公网或使用云凭证。
type testKodoRegions struct{}

// Resolve 返回测试录制源的管理路由。
func (testKodoRegions) Resolve(_ context.Context, _, _ string) (kodo.RegionRoutes, error) {
	routes := kodo.RegionRoutes{List: "https://list.example.test", Stat: "https://stat.example.test"}
	return routes, nil
}

// digest 从测试凭证构造服务端注册的摘要。
func digest(value string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

// call 构造一个不访问公网的实际 HTTP 路由请求。
func call(routes http.Handler, method, path, token, origin, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	request.Header.Set("Idempotency-Key", key)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	return response
}

// parallelCalls 收集并发请求结果，由主测试协程做断言。
func parallelCalls(count int, invoke func(int) *httptest.ResponseRecorder) []*httptest.ResponseRecorder {
	responses := make([]*httptest.ResponseRecorder, count)
	var pending sync.WaitGroup
	for index := range responses {
		pending.Go(func() { responses[index] = invoke(index) })
	}
	pending.Wait()
	return responses
}

// requireStatus 报告预期与实际 HTTP 状态，不输出客户端数据。
func requireStatus(t *testing.T, response *httptest.ResponseRecorder, expected int) {
	t.Helper()
	if response.Code != expected {
		t.Fatalf("期望 HTTP %d，实际 %d", expected, response.Code)
	}
}
