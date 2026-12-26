// 集成测试通过实际路由和隔离的 PostgreSQL 验证业务边界。
package integration_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/admin"
	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/authz"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/router"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/assistant"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
	"github.com/sunqirui1987/pi-las/api/service/projecttoken"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
	"gorm.io/gorm"
)

const (
	consoleOrigin = "https://console.example.test"
	testKodoKey   = "0123456789abcdef0123456789abcdef"
	consoleToken  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	publicToken   = "pi_client_test-client-credential-not-for-production"
	otherToken    = "test-other-account-credential-not-for-production"
	readonlyToken = "test-read-only-credential-not-for-production"
)

// newMemberTestRouter 初始化普通账号的测试会话，再装配真实路由。
// objects 为空时默认拒绝所有对象读取；数据集测试可显式注入模拟对象存储。
func newMemberTestRouter(t *testing.T, objects dataset.Storage) http.Handler {
	t.Helper()
	return assembleTestRoutes(t, newMemberTestDatabase(t), objects)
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
		{ID: "alpha", Email: "alpha@example.test", Name: "Alpha", Role: account.User, PasswordHash: []byte("not-used"), AuthKey: &key, AuthExpiresAt: &expires},
		{ID: "beta", Email: "beta@example.test", Name: "Beta", Role: account.User, PasswordHash: []byte("not-used")},
	}
	if err := db.WithContext(t.Context()).Create(&users).Error; err != nil {
		t.Fatal("无法创建测试账号")
	}
	seedTokens(t, db)
	return db
}

// seedTokens 写入固定测试凭证的摘要，生产环境由用户自行签发。
func seedTokens(t *testing.T, db *gorm.DB) {
	t.Helper()
	tokens := []entity.ProjectToken{
		{ID: "client", Name: "Client", Digest: digest(publicToken), ProjectID: domain.WorkspaceID, ClientType: auth.ProjectTokenClientType, Actions: []string{}},
		{ID: "reader", Name: "Reader", Digest: digest(readonlyToken), ProjectID: domain.WorkspaceID, Actions: []string{authz.ReadWorkflow}},
		{ID: "other", Name: "Other", Digest: digest(otherToken), ProjectID: "beta", Actions: []string{authz.ReadWorkflow}},
	}
	if err := db.WithContext(t.Context()).Create(&tokens).Error; err != nil {
		t.Fatal("无法登记测试令牌")
	}
}

// assembleTestRoutes 针对已迁移的数据库装配业务路由，不预置账号。
func assembleTestRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage) http.Handler {
	t.Helper()
	return assembleAssistantTestRoutes(t, db, objects, nil)
}

// assembleAssistantTestRoutes 可显式注入上游模拟，不修改生产分支。
func assembleAssistantTestRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage, upstream assistant.UpstreamFactory) http.Handler {
	t.Helper()
	return assembleProvisioningRoutes(t, db, objects, upstream, nil)
}

// assembleProvisioningRoutes 注入 Agent 配置替身，不改变助手会话逻辑。
func assembleProvisioningRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage, upstream assistant.UpstreamFactory, provisioner operator.AgentProvisioner) http.Handler {
	t.Helper()
	return assembleModelTestRoutes(t, db, objects, upstream, provisioner, nil, nil)
}

// assembleModelTestRoutes 允许隔离替换模型连接和对象传输，仍使用真实回执、路由和授权仓储。
func assembleModelTestRoutes(t *testing.T, db *gorm.DB, objects dataset.Storage, upstream assistant.UpstreamFactory, provisioner operator.AgentProvisioner, isolated dataset.TestStorage, connect modeltest.Connect) http.Handler {
	t.Helper()
	return assembleFixtureRoutes(t, db, consoleOrigin, objects, upstream, provisioner, isolated, connect)
}

// assembleFixtureRoutes 允许显式本地点验入口使用回环原点；其余用例保留 HTTPS 原点。
func assembleFixtureRoutes(t *testing.T, db *gorm.DB, origin string, objects dataset.Storage, upstream assistant.UpstreamFactory, provisioner operator.AgentProvisioner, isolated dataset.TestStorage, connect modeltest.Connect) http.Handler {
	t.Helper()
	database := store.NewDatabase(db)
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	if objects == nil {
		objects = kodo.NewClient(grants)
	}
	tokens := store.NewProjectTokenRepository(database)
	authenticator := auth.NewProjectAuthenticator(tokens)
	operatorDirectory := store.NewOperatorDirectory(database)
	catalog := operator.NewCatalog(operatorDirectory)
	receipts := store.NewReceiptRepository(database)
	workflowService := workflow.NewWorkflowService(store.NewWorkflowRepository(database), catalog)
	workflows := handler.NewWorkflowHandler(workflowService, receipts)
	repository := store.NewDatasetRepository(database)
	datasets := dataset.NewDatasetService(repository, objects)
	targets := dataset.NewTargetService(repository, grants)
	datasetHandler := handler.NewDatasetHandler(datasets, targets, receipts)
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	runData := dataset.NewRunData(repository, kodo.NewRunStorage(grants))
	runs := execution.NewService(store.NewExecutionRepository(database, grants), workflowService, operatorDirectory, runData, targets, accounts, tokens, nil)
	agentSettings, err := store.NewAssistantSettingsRepository(db, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	agentService := assistant.NewSettingsService(agentSettings)
	if isolated == nil {
		isolated = kodo.NewTestClient(grants)
	}
	if connect == nil {
		connect = agentService.ConnectModelTest
	}
	if provisioner == nil {
		provisioner = assistant.NewProvisioner(agentService)
	}
	registry := operator.NewRegistry(operatorDirectory, provisioner)
	settings := admin.NewService(accounts, grants, registry, receipts, testKodoRegions{})
	canvasAssistant := assistant.NewService(t.Context(), agentSettings, store.NewAssistantRepository(database), workflowService, catalog, accounts, upstream)
	t.Cleanup(func() {
		if err := canvasAssistant.Wait(); err != nil {
			t.Error(err)
		}
	})
	return router.New(authenticator, origin, router.Handlers{
		AssistantSettings: agentService,
		Assistant:         handler.NewAssistantHandler(canvasAssistant),
		Admin:             settings,
		Tokens:            handler.NewProjectTokenHandler(projecttoken.NewService(tokens)),
		Accounts:          handler.NewAccountHandler(accounts, strings.HasPrefix(origin, "https://")),
		Workflows:         workflows,
		Runs:              handler.NewExecutionHandler(runs, receipts),
		Operators:         handler.NewOperatorHandler(catalog),
		ModelTests:        handler.NewModelTestHandler(modeltest.NewService(operatorDirectory, store.NewModelTestRepository(database, grants), accounts, connect, dataset.NewOperatorTestData(datasets, isolated, grants)), receipts),
		Datasets:          datasetHandler,
		Releases:          handler.NewReleaseHandler(dataset.NewReleaseService(datasets, store.NewDatasetRepository(database), objects.(dataset.ObjectWriter)), receipts),
	})
}

// testKodoRegions 模拟 UC 发现，不连接公网或使用云凭证。
type testKodoRegions struct{}

// Resolve 仅在目录授权写入时返回上传路由。
func (testKodoRegions) Resolve(_ context.Context, _, _ string, upload bool) (kodo.RegionRoutes, error) {
	routes := kodo.RegionRoutes{List: "https://list.example.test", Stat: "https://stat.example.test"}
	if upload {
		routes.Upload = "https://upload.example.test"
	}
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
	if token == consoleToken {
		request.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: token})
	} else {
		request.Header.Set("Authorization", "Bearer "+token)
	}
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
