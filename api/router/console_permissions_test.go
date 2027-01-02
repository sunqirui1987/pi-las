// 本文件通过控制台路由验证成员与管理员的权限边界。
package router_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/migration"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/testdb"
	"gorm.io/gorm"
)

// permissionsFixture 建立三个可独立登录的账号。
func permissionsFixture(t *testing.T) (http.Handler, *gorm.DB, string, account.Profile, account.Profile) {
	t.Helper()
	db := testdb.Open(t)
	if err := migration.Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	accounts := account.NewAccountService(store.NewAccountRepository(store.NewDatabase(db)))
	platform := account.CreateInput{Name: "平台", Email: "platform@example.test", Password: testPassword}
	if err := accounts.Bootstrap(t.Context(), platform); err != nil {
		t.Fatal(err)
	}
	routes := assembleTestRoutes(t, db, nil)
	manager := loginKey(t, routes, platform.Email, account.PlatformAdmin)
	reader := addTestUser(t, routes, manager, "reader@example.test")
	writer := addTestUser(t, routes, manager, "writer@example.test")
	return routes, db, manager, reader, writer
}

// addTestUser 由管理员直接创建普通成员，检查回执不泄露密码或签发登录会话。
func addTestUser(t *testing.T, routes http.Handler, manager string, email string) account.Profile {
	t.Helper()
	body := `{"name":"测试成员","role":"user","email":"` + email + `","password":"` + testPassword + `"}`
	created := accountCall(routes, "POST", usersPath, manager, consoleOrigin, body)
	requireStatus(t, created, http.StatusCreated)
	var member account.Profile
	if err := json.Unmarshal(created.Body.Bytes(), &member); err != nil {
		t.Fatal("无法读取成员资料")
	}
	if member.Email != email || member.ID == "" || member.Role != account.Member || member.Disabled {
		t.Fatal("未收到有效的普通成员资料")
	}
	if strings.Contains(created.Body.String(), "password") || created.Header().Get("Set-Cookie") != "" {
		t.Fatal("添加成员不能回显密码或签发会话")
	}
	return member
}

// TestKodoPermissionIsolation 验证管理员编辑凭证及共享录制源的读权限；七牛路由查询为模拟。
func TestKodoPermissionIsolation(t *testing.T) {
	routes, db, platform, first, second := permissionsFixture(t)
	reader := loginKey(t, routes, first.Email, account.Member)
	writer := loginKey(t, routes, second.Email, account.Member)
	alpha := "/internal/admin/storage"
	beta := usersPath + "/" + second.ID + "/storage"
	const endpoint = "https://samples.s3.cn-south-1.qiniucs.com"
	const downloadDomain = "http://download.example.test"
	payload := `{"purpose":"recording","bucket":"samples","prefix":"lab/","s3_endpoint":"` + endpoint + `","download_domain":"","access_key":"fake-key","secret_key":"fake-secret"}`
	mismatched := strings.Replace(payload, "samples.s3.", "other.s3.", 1)
	requireStatus(t, accountCall(routes, "POST", alpha, platform, consoleOrigin, mismatched), http.StatusBadRequest)
	requireStatus(t, accountCall(routes, "POST", alpha, platform, consoleOrigin, payload), http.StatusNoContent)
	listed := accountCall(routes, "GET", alpha, platform, "", "")
	requireStatus(t, listed, http.StatusOK)
	var connections []admin.Grant
	if err := json.Unmarshal(listed.Body.Bytes(), &connections); err != nil || len(connections) != 1 || connections[0].ID == "" {
		t.Fatal("管理区未返回连接标识")
	}
	if strings.Contains(listed.Body.String(), "access_key") || strings.Contains(listed.Body.String(), "secret_key") {
		t.Fatal("管理列表不应回显连接凭证")
	}
	id := connections[0].ID
	connectionPath := alpha + "/" + id
	assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, "", "fake-key", "fake-secret")
	// 访问域名仅校验原点格式，后台端点和密钥始终独立保存。
	for _, input := range []struct {
		value string
		saved string
	}{
		{endpoint, endpoint},
		{"http://custom.example.org:8080", "http://custom.example.org:8080"},
		{"videos.example.org/", "https://videos.example.org"},
		{"https://other.s3.cn-east-1.qiniucs.com", "https://other.s3.cn-east-1.qiniucs.com"},
	} {
		custom := strings.Replace(payload, `"download_domain":""`, `"download_domain":"`+input.value+`"`, 1)
		requireStatus(t, accountCall(routes, "PUT", connectionPath, platform, consoleOrigin, custom), http.StatusNoContent)
		assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, input.saved, "fake-key", "fake-secret")
	}
	updated := strings.NewReplacer(`"download_domain":""`, `"download_domain":"`+downloadDomain+`"`, "fake-key", "new-key", "fake-secret", "new-secret").Replace(payload)
	requireStatus(t, accountCall(routes, "PUT", connectionPath, platform, consoleOrigin, updated), http.StatusNoContent)
	assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, downloadDomain, "new-key", "new-secret")
	var saved entity.KodoConnection
	if err := db.WithContext(t.Context()).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, id).Take(&saved).Error; err != nil {
		t.Fatal("无法验证存储凭证持久化")
	}
	if len(saved.Credentials) == 0 || strings.Contains(string(saved.Credentials), "new-key") || strings.Contains(string(saved.Credentials), "new-secret") {
		t.Fatal("存储凭证须以密文保存")
	}
	legacy := saved
	legacy.ID = "legacy-source"
	legacy.WorkspaceID = first.ID
	if err := db.WithContext(t.Context()).Create(&legacy).Error; err != nil {
		t.Fatal("无法建立旧个人目录夹具")
	}
	requireStatus(t, accountCall(routes, "GET", alpha+"/"+legacy.ID, platform, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "PUT", beta+"/"+id, platform, consoleOrigin, payload), http.StatusNotFound)
	requireStatus(t, accountCall(routes, "GET", alpha, reader, "", ""), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "GET", connectionPath, reader, "", ""), http.StatusForbidden)
	requireStatus(t, accountCall(routes, "PUT", connectionPath, reader, consoleOrigin, updated), http.StatusForbidden)
	requireStatus(t, call(routes, "GET", connectionPath, publicToken, "", "", ""), http.StatusUnauthorized)
	locations := "/internal/datasets/locations"
	assertLocation(t, routes, locations, reader, id)
	assertLocation(t, routes, locations, writer, id)
	personal := accountCall(routes, "GET", "/internal/storage", reader, "", "")
	requireStatus(t, personal, http.StatusNotFound)
	repo, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	automation := auth.WithIdentity(t.Context(), auth.Identity{Subject: "client", WorkspaceID: domain.WorkspaceID, Kind: auth.APIKey})
	location := storage.Location{ConnectionID: id, Bucket: "samples", Prefix: "lab/sub/"}
	member := auth.WithIdentity(t.Context(), auth.Identity{Subject: first.ID, WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession})
	if _, err := repo.ReadConnection(automation, domain.WorkspaceID, location); err == nil {
		t.Fatal("客户 API 不得使用控制台录制来源")
	}
	connection, err := repo.ReadConnection(member, domain.WorkspaceID, location)
	if err != nil || connection.S3Endpoint != endpoint || connection.DownloadDomain != downloadDomain {
		t.Fatal("成员应能使用已保存的端点和访问域名")
	}
	location.Prefix = "other/"
	if _, err := repo.ReadConnection(member, domain.WorkspaceID, location); err == nil {
		t.Fatal("成员不得读取已配置目录之外的录制")
	}
	location.Prefix = "lab/sub/"
	requireStatus(t, accountCall(routes, "PATCH", connectionPath, platform, consoleOrigin, `{"disabled":true}`), http.StatusNoContent)
	assertLocation(t, routes, locations, reader, "")
	if _, err := repo.ReadConnection(member, domain.WorkspaceID, location); err == nil {
		t.Fatal("停用目录后成员读取应立即拒绝")
	}
	assertKodoSettings(t, accountCall(routes, "GET", connectionPath, platform, "", ""), endpoint, downloadDomain, "new-key", "new-secret")
}

// assertKodoSettings 验证单条管理员回填响应与禁止缓存策略，不输出密钥值。
func assertKodoSettings(t *testing.T, response *httptest.ResponseRecorder, endpoint, downloadDomain, accessKey, secretKey string) {
	t.Helper()
	requireStatus(t, response, http.StatusOK)
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatal("凭证响应须限制在同源且不能缓存")
	}
	var values struct {
		Endpoint    string `json:"s3_endpoint"`
		Download    string `json:"download_domain"`
		AccessKey   string `json:"access_key"`
		SecretKey   string `json:"secret_key"`
		NeedsUpdate *bool  `json:"credentials_need_update"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &values); err != nil {
		t.Fatal("无法解析存储编辑配置")
	}
	if values.Endpoint != endpoint || values.Download != downloadDomain || values.AccessKey != accessKey || values.SecretKey != secretKey || values.NeedsUpdate == nil || *values.NeedsUpdate != (accessKey == "" && secretKey == "") {
		t.Fatal("管理区未回填已保存的连接配置")
	}
}

// TestKodoCredentialRecovery 验证旧凭证不可读时停止签名，且仅管理员可在原连接恢复访问。
func TestKodoCredentialRecovery(t *testing.T) {
	routes, db, platform, first, _ := permissionsFixture(t)
	reader := loginKey(t, routes, first.Email, account.Member)
	database := store.NewDatabase(db)
	repo, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://samples.s3.cn-south-1.qiniucs.com"
	const download = "https://storage-recovery.example.test"
	const accessKey = "recovery-fixture-ak"
	const secretKey = "recovery-fixture-sk"
	location := storage.Location{ConnectionID: "kodo_recovery", Bucket: "samples", Prefix: "recovery-fixture/"}
	grant := kodo.Connection{
		WorkspaceID:    domain.WorkspaceID,
		Location:       location,
		Purpose:        storage.Recording,
		S3Endpoint:     endpoint,
		DownloadDomain: download,
		AccessKey:      accessKey,
		SecretKey:      secretKey,
	}
	// 模拟已有连接无法用当前网关密钥打开，不访问真实七牛服务。
	oldRepo, err := store.NewKodoRepository(database, []byte(strings.Repeat("a", 32)))
	if err != nil {
		t.Fatal(err)
	}
	if err := oldRepo.Save(t.Context(), grant, true); err != nil {
		t.Fatal(err)
	}
	recordings := store.NewDatasetRepository(database)
	count := 1
	input := dataset.Dataset{
		ID:          "ds_credential_recovery",
		Name:        "credential-recovery",
		DisplayName: "凭证恢复夹具",
		Source:      dataset.SourceKodo,
		Location:    location,
		Episodes:    &count,
	}
	if err := recordings.InsertDataset(t.Context(), domain.WorkspaceID, input); err != nil {
		t.Fatal(err)
	}
	member := auth.WithIdentity(t.Context(), auth.Identity{Subject: first.ID, WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession})
	client := kodo.NewClient(repo)
	err = client.AuthorizeRead(member, domain.WorkspaceID, location)
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "STORAGE_UNAVAILABLE" || !strings.Contains(problem.Message, "重新填写") {
		t.Fatal("无法解密时应拒绝读取，并提供更新凭证的指引")
	}

	path := "/internal/admin/storage/" + location.ConnectionID
	requireStatus(t, accountCall(routes, http.MethodGet, path, reader, "", ""), http.StatusForbidden)
	var logs bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&logs))
	change := workflow.Change{Name: "凭证恢复测试"}
	change.Graph.Edges = []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}
	created := accountCall(routes, http.MethodPost, consoleWorkflows, reader, consoleOrigin, testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	runs := consoleWorkflows + "/" + flow.ID + "/runs"
	body := testDatasetJSON(t, flowrun.Request{Revision: flow.Revision, DatasetID: input.ID})
	start := httptest.NewRequestWithContext(ctx, http.MethodPost, runs, strings.NewReader(body))
	start.Header.Set("Content-Type", "application/json")
	start.Header.Set("Origin", consoleOrigin)
	start.Header.Set("Idempotency-Key", "credential-recovery")
	start.Header.Set("Authorization", "Bearer "+reader)
	failed := httptest.NewRecorder()
	routes.ServeHTTP(failed, start)
	runProblem := workflowResponse[domain.Error](t, failed, http.StatusBadGateway)
	if runProblem.Code != "STORAGE_UNAVAILABLE" || runProblem.RequestID == "" || runProblem.RequestID != failed.Header().Get(handler.RequestIDHeader) {
		t.Fatal("运行预检应返回可定位的存储错误")
	}
	if !strings.Contains(logs.String(), runProblem.RequestID) || !strings.Contains(logs.String(), "credentials_unreadable") {
		t.Fatal("运行日志须保留请求关联和故障原因")
	}
	var rejectedRuns int64
	if err := db.WithContext(t.Context()).Model(&entity.WorkflowRun{}).
		Where("workspace_id = ? AND workflow_id = ?", domain.WorkspaceID, flow.ID).Count(&rejectedRuns).Error; err != nil || rejectedRuns != 0 {
		t.Fatal("预检失败不得写入运行回执")
	}
	logs.Reset()
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	request.Header.Set("Authorization", "Bearer "+platform)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	assertKodoSettings(t, response, endpoint, download, "", "")
	requestID := response.Header().Get(handler.RequestIDHeader)
	for _, item := range []string{requestID, "load_credentials", "credentials_unreadable", location.ConnectionID} {
		if item == "" || !strings.Contains(logs.String(), item) {
			t.Fatal("回填日志须提供关联编号和故障原因")
		}
	}
	for _, secret := range []string{accessKey, secretKey, download, endpoint, location.Prefix, platform} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("回填日志不得记录私有配置或会话凭证")
		}
	}

	payload := `{"purpose":"recording","bucket":"samples","prefix":"recovery-fixture/","s3_endpoint":"` + endpoint + `","download_domain":"` + download + `","access_key":"replacement-ak","secret_key":"replacement-sk"}`
	requireStatus(t, accountCall(routes, http.MethodPut, path, reader, consoleOrigin, payload), http.StatusForbidden)
	incomplete := strings.Replace(payload, "replacement-sk", "", 1)
	requireStatus(t, accountCall(routes, http.MethodPut, path, platform, consoleOrigin, incomplete), http.StatusBadRequest)
	assertKodoSettings(t, accountCall(routes, http.MethodGet, path, platform, "", ""), endpoint, download, "", "")
	requireStatus(t, accountCall(routes, http.MethodPut, path, platform, consoleOrigin, payload), http.StatusNoContent)
	assertKodoSettings(t, accountCall(routes, http.MethodGet, path, platform, "", ""), endpoint, download, "replacement-ak", "replacement-sk")
	bound, err := recordings.Dataset(t.Context(), domain.WorkspaceID, input.ID)
	if err != nil || bound.Location != location {
		t.Fatal("凭证更新不得改变已有数据集绑定")
	}
	if err := client.AuthorizeRead(member, domain.WorkspaceID, bound.Location); err != nil {
		t.Fatal("已有数据集引用的连接和目录应恢复可用")
	}
}

// assertLocation 检查数据集选择器只收到预期连接；空标识表示没有可读目录。
func assertLocation(t *testing.T, routes http.Handler, path string, authKey string, id string) {
	t.Helper()
	response := accountCall(routes, "GET", path, authKey, "", "")
	requireStatus(t, response, http.StatusOK)
	var page struct {
		Items []storage.Location `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal("无法读取授权目录")
	}
	if id == "" && len(page.Items) != 0 || id != "" && (len(page.Items) != 1 || page.Items[0].ConnectionID != id) {
		t.Fatal("返回了不符合预期的授权目录")
	}
}

// assertOperators 检查公开契约包含预期字段并遮蔽私有配置。
func assertOperators(t *testing.T, body string, present, absent []string) {
	t.Helper()
	for _, item := range present {
		if !strings.Contains(body, item) {
			t.Fatalf("目录缺少 %s", item)
		}
	}
	for _, item := range append(absent, "private-origin-marker") {
		if strings.Contains(body, item) {
			t.Fatalf("目录泄露了不可见字段或条目 %s", item)
		}
	}
}

// TestMemberTokens 验证成员列表只包含本工作台元数据，创建响应和日志隔离凭证。
func TestMemberTokens(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)
	const path = "/internal/tokens"
	requireStatus(t, accountCall(routes, http.MethodGet, path, "", "", ""), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodGet, path, publicToken, "", "", ""), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, path, publicToken, consoleOrigin, "", `{"name":"CI"}`), http.StatusUnauthorized)

	list := call(routes, http.MethodGet, path, consoleToken, "", "", "")
	requireStatus(t, list, http.StatusOK)
	var tokens []admin.Token
	decoder := json.NewDecoder(list.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&tokens); err != nil || len(tokens) != 1 ||
		tokens[0].ID != "client" || tokens[0].Name != "Client" || tokens[0].CreatedAt.IsZero() {
		t.Fatal("成员列表应只返回当前工作台的令牌编号、名称和创建时间")
	}

	foreign := call(routes, "POST", path+"/other/display", consoleToken, consoleOrigin, "", "")
	if len(workflowResponse[[]admin.DisplayToken](t, foreign, http.StatusOK)) != 0 {
		t.Fatal("成员不能按编号查看其他工作台的 Key")
	}
	promoteFixtureActor(t, db)
	var logs bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&logs))
	request := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(`{"name":"private-token-name","expires_in_days":7}`))
	request.Header.Set("Origin", consoleOrigin)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+consoleToken)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	requireStatus(t, response, http.StatusCreated)
	var issued admin.IssuedToken
	if err := json.Unmarshal(response.Body.Bytes(), &issued); err != nil || issued.Secret == "" ||
		issued.Name != "private-token-name" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("管理员创建令牌后应在禁止缓存的响应中收到明文")
	}
	if time.Until(issued.ExpiresAt).Round(time.Minute) != 7*24*time.Hour {
		t.Fatal("未按指定天数签发 Key")
	}
	for _, body := range []string{`{"name":"CI","expires_in_days":0}`, `{"name":"CI","expires_in_days":3651}`, `{"name":"CI","expires_in_days":1.5}`} {
		requireStatus(t, call(routes, "POST", path, consoleToken, consoleOrigin, "", body), 400)
	}
	var event map[string]any
	requestID := response.Header().Get(handler.RequestIDHeader)
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil || requestID == "" ||
		event["request_id"] != requestID || event["actor_id"] != "alpha" ||
		event["route"] != "POST /internal/tokens" || event["status"] != float64(http.StatusCreated) {
		t.Fatal("令牌创建日志缺少请求编号、操作人或结果")
	}
	saved := call(routes, "POST", path+"/display", consoleToken, consoleOrigin, "", "")
	requireStatus(t, saved, 200)
	if !strings.Contains(saved.Body.String(), issued.Secret) || strings.Contains(saved.Body.String(), digest(issued.Secret)) {
		t.Fatal("创建人应可读取自己的原值，不能取得认证摘要")
	}
	for _, private := range []string{consoleToken, issued.Name, issued.Secret, digest(issued.Secret)} {
		if strings.Contains(logs.String(), private) {
			t.Fatal("令牌创建日志泄露凭证或请求内容")
		}
	}
}

// TestPlatformSettingsBoundary 验证平台设置全部拒绝普通成员、客户凭证和跨原点写入。
func TestPlatformSettingsBoundary(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)
	for _, pattern := range []string{
		"GET /internal/admin/model-connection",
		"PUT /internal/admin/model-connection",
		"GET /internal/admin/las-connection",
		"PUT /internal/admin/las-connection",
		"GET /internal/admin/users",
		"POST /internal/admin/users",
		"PUT /internal/admin/users/beta/password",
		"PATCH /internal/admin/users/beta",
		"GET /internal/admin/storage",
		"GET /internal/admin/storage/example",
		"POST /internal/admin/storage",
		"PUT /internal/admin/storage/example",
		"PATCH /internal/admin/storage/example",
		"POST /internal/tokens",
		"DELETE /internal/admin/tokens/client",
	} {
		t.Run(pattern, func(t *testing.T) {
			method, path, _ := strings.Cut(pattern, " ")
			requireStatus(t, call(routes, method, path, consoleToken, consoleOrigin, "", "{}"), http.StatusForbidden)
			requireStatus(t, call(routes, method, path, publicToken, consoleOrigin, "", "{}"), http.StatusUnauthorized)
			if method != http.MethodGet {
				requireStatus(t, call(routes, method, path, publicToken, otherOrigin, "", "{}"), http.StatusForbidden)
			}
		})
	}
}
