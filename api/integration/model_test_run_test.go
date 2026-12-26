// 本文件通过真实路由、PostgreSQL 与官方 SDK 验证真实样本测试；云端通信使用显式替身。
package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modeltest"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/contracts"
	"gorm.io/gorm"
)

const modelSources = "/internal/admin/operator-test-sources"
const lineagePath = "pilas/lineage.v1.json"

var testResultRoot = kodo.Location{ConnectionID: "result", Bucket: "bucket", Prefix: "results/"}

// isolatedModelStorage 在真实授权检查后转存对象字节；模拟可观察写回中的状态。
type isolatedModelStorage struct {
	*datasetStorage
	grants    *store.KodoRepository
	beforePut func()
	verified  func(kodo.Object)
	fail      bool
}

// AuthorizeRead 使用与实际 Kodo 客户端相同的隔离授权查询。
func (s *isolatedModelStorage) AuthorizeRead(ctx context.Context, project string, loc kodo.Location) error {
	_, err := s.grants.TestConnection(ctx, project, loc)
	return err
}

// Verify 复查隔离授权和当前对象版本，允许测试停用结果区。
func (s *isolatedModelStorage) Verify(ctx context.Context, project string, loc kodo.Location, obj kodo.Object) error {
	if err := s.AuthorizeRead(ctx, project, loc); err != nil {
		return err
	}
	if err := s.datasetStorage.Verify(ctx, project, loc, obj); err != nil {
		return err
	}
	if s.verified != nil {
		s.verified(obj)
	}
	return nil
}

// ReadSmall 在权限和对象版本一致时读取测试存储中的持久字节。
func (s *isolatedModelStorage) ReadSmall(ctx context.Context, project string, loc kodo.Location, obj kodo.Object, limit int64) ([]byte, error) {
	if err := s.Verify(ctx, project, loc, obj); err != nil {
		return nil, err
	}
	return s.datasetStorage.ReadSmall(ctx, project, loc, obj, limit)
}

// Put 只新增对象；回调检查半成品不可见并可模拟写入失败。
func (s *isolatedModelStorage) Put(ctx context.Context, project string, loc kodo.Location, key string, body []byte) (kodo.Object, error) {
	if s.beforePut != nil {
		s.beforePut()
	}
	if s.fail {
		return kodo.Object{}, domain.Problem("STORAGE_UNAVAILABLE", "upload", "模拟结果区写入失败")
	}
	if err := s.AuthorizeRead(ctx, project, loc); err != nil {
		return kodo.Object{}, err
	}
	return s.datasetStorage.Put(ctx, project, loc, key, body)
}

// modelRecording 加载独立于平台生成的本地 LeRobot 夹具，轨迹分片供多个 Episode 共用。
func modelRecording(t *testing.T) *datasetStorage {
	t.Helper()
	root := "../../data/input/project1"
	storage := &datasetStorage{bodies: map[string][]byte{}}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		key := "raw/episodes/" + filepath.ToSlash(name)
		storage.bodies[key] = body
		storage.objects = append(storage.objects, kodo.Object{Key: key, Hash: "source-fixture", Size: int64(len(body)), PutTime: 1})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return storage
}

// modelEvidenceUpstream 断言会话、消息和证据机位，不连接真实模型。
type modelEvidenceUpstream struct {
	t                      *testing.T
	created, sent, queried int
	message                string
	resultErr              error
	firstFrames            [][]byte
}

// CreateTest 验证登记版本的提示词。
func (u *modelEvidenceUpstream) CreateTest(_ context.Context, prompt string) (string, error) {
	u.created++
	if prompt != "测试提示词" {
		u.t.Fatal("模型测试未使用登记提示词")
	}
	return "session_test", nil
}

// SendEvidence 解码全部派发 JPEG，并保留首轮以和选定机位的独立读取比对。
func (u *modelEvidenceUpstream) SendEvidence(_ context.Context, session string, frames [][]byte) (string, error) {
	u.sent++
	if session != "session_test" || len(frames) == 0 || len(frames) > 16 {
		u.t.Fatalf("测试应向原会话发送有界抽样帧，实际 %d", len(frames))
	}
	for _, frame := range frames {
		if _, err := jpeg.Decode(bytes.NewReader(frame)); err != nil {
			u.t.Fatal("派发内容必须是 JPEG", err)
		}
	}
	if u.sent == 1 {
		u.firstFrames = frames
	}
	return "message_test", nil
}

// TestEvents 只允许查询原会话和原消息。
func (u *modelEvidenceUpstream) TestEvents(_ context.Context, session, message string) (string, bool, error) {
	u.queried++
	if session != "session_test" || message != u.message {
		u.t.Fatal("未查询原会话或消息")
	}
	if u.resultErr != nil {
		return "", true, u.resultErr
	}
	return "success", true, nil
}

// TestModelTestAPI 验证受理、授权、结果不可见窗口、串联、正式输入隔离与恢复。
func TestModelTestAPI(t *testing.T) {
	ctx := t.Context()
	db := newMemberTestDatabase(t)
	manager := assistantTestAccount(t, db, "manager", account.PlatformAdmin)
	database := store.NewDatabase(db)
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	for _, grant := range []kodo.Connection{
		{Project: domain.WorkspaceID, Location: datasetRoot},
		{Project: domain.WorkspaceID, Location: testResultRoot, ResultOnly: true, UploadOrigin: "https://upload.example.test"},
	} {
		grant.AccessKey = "fixture-ak"
		grant.SecretKey = "fixture-sk"
		if err := grants.Save(ctx, grant, true); err != nil {
			t.Fatal(err)
		}
	}
	objects := modelRecording(t)
	// 对象替身只负责内容，源和结果权限仍分别由真实仓储检查。
	isolated := &isolatedModelStorage{
		datasetStorage: &datasetStorage{readRoot: &testResultRoot, bodies: map[string][]byte{}},
		grants:         grants,
	}
	upstream := &modelEvidenceUpstream{t: t, message: "message_test"}
	connect := func(_ context.Context, config operator.InvocationConfig) (modeltest.Upstream, string, error) {
		if config.AgentID != "agent_selected" || config.AgentVersion != 3 || config.EnvironmentID != "env_selected" {
			t.Fatal("没有固定登记版本的 Agent 和环境")
		}
		return upstream, "revision_test", nil
	}
	provisioner := &registrationProvisioner{available: true, environments: 1}
	routes := assembleModelTestRoutes(t, db, objects, nil, provisioner, isolated, connect)
	repository := store.NewModelTestRepository(database, grants)
	directory := store.NewOperatorDirectory(database)
	accounts := account.NewAccountService(store.NewAccountRepository(database))
	data := dataset.NewOperatorTestData(dataset.NewDatasetService(store.NewDatasetRepository(database), objects), isolated, grants)
	worker := modeltest.NewService(directory, repository, accounts, connect, data)
	register := func(key string) operator.Version {
		t.Helper()
		result := keyedConsolePost(routes, "/internal/admin/operators/managed", manager, consoleOrigin, key, `{"name":"独立测试","model_id":"test/selected","prompt":"测试提示词"}`)
		requireStatus(t, result, http.StatusCreated)
		version := registeredVersion(t, result)
		if !version.HasDatasetPorts() {
			t.Fatal("模型版本必须固定一进一出数据集契约")
		}
		return version
	}
	version := register("first-model")
	adminPath := operatorTestPath(version)
	assertOperatorAvailability(t, directory, version, "UNAVAILABLE")
	adminGet := func(path string) *httptest.ResponseRecorder {
		return accountCall(routes, http.MethodGet, path, manager, "", "")
	}
	submit := func(path, key, body string) *httptest.ResponseRecorder {
		return keyedConsolePost(routes, path+"/tests", manager, consoleOrigin, key, body)
	}
	process := func() {
		t.Helper()
		if err := worker.ProcessNext(ctx); err != nil {
			t.Fatal(err)
		}
	}
	result := func(path string, run modeltest.View) modeltest.View {
		t.Helper()
		return decodeModelTest(t, adminGet(path+"/tests/"+run.ID), http.StatusOK)
	}
	location := datasetRoot
	location.Prefix += "episodes/"
	checkInput, err := json.Marshal(dataset.Registration{Format: dataset.LeRobotV3, Location: &location})
	if err != nil {
		t.Fatal(err)
	}
	checked := accountCall(routes, http.MethodPost, consoleDatasets+"/directory-check", manager, consoleOrigin, string(checkInput))
	requireStatus(t, checked, http.StatusOK)
	var directoryCheck dataset.DirectoryCheck
	if err := json.Unmarshal(checked.Body.Bytes(), &directoryCheck); err != nil || directoryCheck.Revision == "" {
		t.Fatal("未取得源录制目录修订", err)
	}
	registration, err := json.Marshal(dataset.DirectoryImport{
		Name:     "Episodes",
		Format:   dataset.LeRobotV3,
		Location: &location,
		Revision: directoryCheck.Revision,
	})
	if err != nil {
		t.Fatal(err)
	}
	registered := keyedConsolePost(routes, consoleDatasets, manager, consoleOrigin, "model-dataset", string(registration))
	requireStatus(t, registered, http.StatusCreated)
	var item dataset.Dataset
	if err := json.Unmarshal(registered.Body.Bytes(), &item); err != nil || item.ID == "" {
		t.Fatal("未登记源录制", err)
	}
	body := modelDatasetBody(t, adminGet(modelSources+"/"+item.ID), item.ID, 1)
	assertUnavailableTestSources(t, routes, manager, item.ID)
	requireStatus(t, call(routes, http.MethodGet, modelSources, consoleToken, "", "", ""), http.StatusForbidden)
	requireStatus(t, call(routes, http.MethodPost, adminPath+"/tests", consoleToken, consoleOrigin, "member", body), http.StatusForbidden)
	requireStatus(t, keyedConsolePost(routes, adminPath+"/tests", manager, "https://other.example.test", "origin", body), http.StatusForbidden)
	requireStatus(t, submit(adminPath, "confirm", strings.Replace(body, "true", "false", 1)), http.StatusBadRequest)
	requireStatus(t, submit(adminPath, "camera", strings.Replace(body, "observation.images.front", "missing", 1)), http.StatusBadRequest)
	requireStatus(t, submit(adminPath, "target", strings.Replace(body, `"result"`, `"test"`, 1)), http.StatusForbidden)
	requireStatus(t, keyedConsolePost(routes, adminPath+"/publish-test", manager, consoleOrigin, "old-publish", "{}"), http.StatusNotFound)
	assertOldVersionsIneligible(t, routes, manager, db, repository, directory, body)
	invalidModel := register("invalid-model")
	invalidPath := operatorTestPath(invalidModel)
	invalid := decodeModelTest(t, submit(invalidPath, "invalid-label", body), http.StatusAccepted)
	upstream.resultErr = domain.Problem("MODEL_REQUEST_FAILED", "", "模拟私有模型诊断")
	isolated.beforePut = func() {
		t.Fatal("模型请求失败不得写入结果区")
	}
	process()
	isolated.beforePut = nil
	failedModel := result(invalidPath, invalid)
	assertModelFailure(t, failedModel, "MODEL_REQUEST_FAILED")
	if failedModel.Selection.DatasetID != item.ID || failedModel.Selection.SampleID == "" || failedModel.Selection.Revision == "" ||
		failedModel.Selection.Camera != "observation.images.front" || failedModel.Selection.TargetConnectionID != "result" {
		t.Fatal("失败回执应保留原测试选择")
	}
	if strings.Contains(adminGet(invalidPath+"/tests/"+invalid.ID).Body.String(), "模拟私有模型诊断") {
		t.Fatal("测试回执不得暴露上游原文")
	}
	assertOperatorAvailability(t, directory, invalidModel, "UNAVAILABLE")
	requireStatus(t, adminGet(modelSources+"/"+invalid.ID), http.StatusNotFound)
	if upstream.created != 1 || upstream.sent != 1 || upstream.queried != 1 {
		t.Fatal("已确认的失败应结束原轮次")
	}
	*upstream = modelEvidenceUpstream{t: t, message: "message_test"}

	run := decodeModelTest(t, submit(adminPath, "run", body), http.StatusAccepted)
	if replay := decodeModelTest(t, submit(adminPath, "run", body), http.StatusAccepted); replay.ID != run.ID || run.Status != modeltest.Queued || upstream.created != 0 {
		t.Fatal("受理应异步，并对相同输入重放原回执")
	}
	requireStatus(t, submit(adminPath, "run", strings.Replace(body, "images.front", "images.wrist", 1)), http.StatusConflict)
	requireStatus(t, adminGet(modelSources+"/"+run.ID), http.StatusNotFound)
	isolated.beforePut = func() {
		if current := result(adminPath, run); current.Status != modeltest.Writing || current.Output != nil {
			t.Fatal("写回过程中不能返回输出引用")
		}
		assertOperatorAvailability(t, directory, version, "UNAVAILABLE")
		requireStatus(t, adminGet(modelSources+"/"+run.ID), http.StatusNotFound)
	}
	process()
	isolated.beforePut = nil
	first := result(adminPath, run)
	assertModelSuccess(t, first)
	assertOperatorAvailability(t, directory, version, "AVAILABLE")
	assertEvidenceCamera(t, accounts, db, data, run.ID, upstream.firstFrames)
	if !strings.Contains(adminGet(modelSources).Body.String(), run.ID) {
		t.Fatal("成功的隔离输出应成为后续测试的候选")
	}
	requireStatus(t, call(routes, http.MethodGet, consoleDatasets+"/"+run.ID+"/preview", consoleToken, "", "", ""), http.StatusNotFound)
	// 第二个独立算子以首个算子的已验证结果为输入。
	secondOperator := register("second-model")
	secondPath := operatorTestPath(secondOperator)
	assertOperatorAvailability(t, directory, secondOperator, "UNAVAILABLE")
	secondBody := modelDatasetBody(t, adminGet(modelSources+"/"+run.ID), run.ID, 0)
	secondRun := decodeModelTest(t, submit(secondPath, "second", secondBody), http.StatusAccepted)
	process()
	second := result(secondPath, secondRun)
	assertModelSuccess(t, second)
	assertOperatorAvailability(t, directory, secondOperator, "AVAILABLE")
	assertOperatorAvailability(t, directory, version, "AVAILABLE")
	assertSDKOutput(t, isolated, first, item.ID, 1, 2)
	assertSDKOutput(t, isolated, second, run.ID, 0, 1)
	if upstream.created != 2 || upstream.sent != 2 || upstream.queried != 2 {
		t.Fatal("两次测试各只能派发一次")
	}

	for _, phase := range []string{modeltest.Creating, modeltest.Sending, modeltest.Writing} {
		t.Run(phase, func(t *testing.T) {
			pending := decodeModelTest(t, submit(adminPath, phase, body), http.StatusAccepted)
			claimInterruptedModelTest(t, db, repository, pending.ID, phase)
			upstream.message = ""
			queries := upstream.queried
			process()
			settled := result(adminPath, pending)
			if upstream.created != 2 || upstream.sent != 2 {
				t.Fatal("恢复不能重复创建或外发")
			}
			switch phase {
			case modeltest.Creating:
				assertModelFailure(t, settled, "MODEL_RESULT_UNKNOWN")
				if upstream.queried != queries {
					t.Fatal("未知会话不能重新查询")
				}
			case modeltest.Sending:
				assertModelSuccess(t, settled)
				if upstream.queried != queries+1 {
					t.Fatal("未知派发只能查询原会话")
				}
			case modeltest.Writing:
				assertModelSuccess(t, settled)
				if upstream.queried != queries {
					t.Fatal("写回恢复不能访问模型")
				}
			}
		})
	}
	upstream.message = "message_test"
	failed := decodeModelTest(t, submit(adminPath, "failed-write", body), http.StatusAccepted)
	isolated.fail = true
	process()
	isolated.fail = false
	assertModelFailure(t, result(adminPath, failed), "TEST_OUTPUT_UNAVAILABLE")
	requireStatus(t, adminGet(modelSources+"/"+failed.ID), http.StatusNotFound)

	stale := decodeModelTest(t, submit(adminPath, "stale", body), http.StatusAccepted)
	for index := range objects.objects {
		if strings.Contains(objects.objects[index].Key, "videos/") {
			objects.objects[index].PutTime++
		}
	}
	process()
	assertModelFailure(t, result(adminPath, stale), "INPUT_REVISION_CHANGED")
	for index := range objects.objects {
		if strings.Contains(objects.objects[index].Key, "videos/") {
			objects.objects[index].PutTime--
		}
	}
	sourceRevoked := decodeModelTest(t, submit(adminPath, "revoke-source", body), http.StatusAccepted)
	objects.revoked.Store(true)
	process()
	assertModelFailure(t, result(adminPath, sourceRevoked), "NO_ALLOWED_ROUTE")
	objects.revoked.Store(false)

	// 在清单最终回读后撤销结果授权。只有提交事务能看到这次撤销。
	revokedDuringWrite := decodeModelTest(t, submit(adminPath, "revoke-at-publication", body), http.StatusAccepted)
	var manifestChecks int
	isolated.verified = func(object kodo.Object) {
		if !strings.HasSuffix(object.Key, lineagePath) {
			return
		}
		manifestChecks++
		if manifestChecks == 2 {
			if err := grants.UpdateStatus(ctx, domain.WorkspaceID, testResultRoot.ConnectionID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	process()
	isolated.verified = nil
	if manifestChecks != 2 {
		t.Fatal("必须在清单回读后触发授权撤销")
	}
	assertModelFailure(t, result(adminPath, revokedDuringWrite), "NO_ALLOWED_ROUTE")
	requireStatus(t, adminGet(modelSources+"/"+revokedDuringWrite.ID), http.StatusNotFound)
	if err := grants.UpdateStatus(ctx, domain.WorkspaceID, testResultRoot.ConnectionID, false); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, adminGet(modelSources+"/"+revokedDuringWrite.ID), http.StatusNotFound)

	revoked := decodeModelTest(t, submit(adminPath, "revoke", body), http.StatusAccepted)
	if err := grants.UpdateStatus(ctx, domain.WorkspaceID, testResultRoot.ConnectionID, true); err != nil {
		t.Fatal(err)
	}
	process()
	assertModelFailure(t, result(adminPath, revoked), "NO_ALLOWED_ROUTE")
	if sources := adminGet(modelSources); strings.Contains(sources.Body.String(), run.ID) || !strings.Contains(sources.Body.String(), item.ID) {
		t.Fatal("撤销目标授权应隐藏隔离结果并保留仍获准的源")
	}
	requireStatus(t, adminGet(modelSources+"/"+run.ID), http.StatusForbidden)
	objects.revoked.Store(true)
	if sources := adminGet(modelSources); sources.Body.String() != `{"items":[]}` {
		t.Fatalf("撤销源权限后应没有候选：%s", sources.Body.String())
	}
	if upstream.sent != 4 || upstream.created != 4 {
		t.Fatal("源修订变化和目标撤销都应阻止外发")
	}
}

// assertUnavailableTestSources 验证待绑定和保存目标不进入候选，直接指定 ID 也不能读取。
func assertUnavailableTestSources(t *testing.T, routes http.Handler, manager *http.Cookie, readableID string) {
	t.Helper()
	inputs := []struct {
		path string
		body string
	}{
		{consoleDatasets, `{"name":"pending","format":"LEROBOT_V3"}`},
		{consoleDatasets + "/targets", `{"name":"output","format":"LEROBOT_V3","connection_id":"result"}`},
	}
	for index, input := range inputs {
		response := keyedConsolePost(routes, input.path, manager, consoleOrigin, "unavailable", input.body)
		requireStatus(t, response, http.StatusCreated)
		var record struct {
			ID string `json:"dataset_id"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &record); err != nil || record.ID == "" {
			t.Fatalf("第 %d 个不可用数据集未返回标识：%v", index, err)
		}
		requireStatus(t, accountCall(routes, http.MethodGet, modelSources+"/"+record.ID, manager, "", ""), http.StatusConflict)
	}
	list := accountCall(routes, http.MethodGet, modelSources, manager, "", "")
	requireStatus(t, list, http.StatusOK)
	var sources struct {
		Items []dataset.TestSource `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &sources); err != nil || len(sources.Items) != 1 || sources.Items[0].ID != readableID {
		t.Fatal("只有已绑定的共享录制应进入测试候选", err)
	}
}

// addActionKey 只在隔离 schema 存统一客户凭证；动作参数保留给旧测试调用点但不参与授权。
func addActionKey(t *testing.T, db *gorm.DB, id, scope string, actions ...string) string {
	t.Helper()
	secret := "pi_client_isolated-integration-only-api-key-" + id
	key := entity.ProjectToken{ID: id, Name: id, ProjectID: scope, Digest: digest(secret), ClientType: auth.ProjectTokenClientType, Actions: actions}
	if err := db.WithContext(t.Context()).Create(&key).Error; err != nil {
		t.Fatal(err)
	}
	return secret
}

// checkExecutionContract 用客户 OpenAPI 校验真实路由的受理和查询响应。
func checkExecutionContract(t *testing.T, method, path string, response *httptest.ResponseRecorder) {
	t.Helper()
	schema, err := contracts.PublicResponse(method, path, response.Code)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(value); err != nil {
		t.Fatal(err)
	}
}

// operatorTestPath 返回控制台管理版本页使用的内部 API 路径。
func operatorTestPath(version operator.Version) string {
	return "/internal/admin/operators/" + version.ID + "/versions/" + version.Version
}

// assertOperatorAvailability 核对独立测试只改变传入的精确公开版本。
func assertOperatorAvailability(t *testing.T, directory *store.OperatorDirectory, version operator.Version, expected string) {
	t.Helper()
	current, err := directory.LookupVersion(t.Context(), domain.WorkspaceID, version.ID, version.Version)
	if err != nil {
		t.Fatal(err)
	}
	if current.Availability != expected {
		t.Fatalf("算子 %s@%s 可用状态为 %s，期望 %s", version.ID, version.Version, current.Availability, expected)
	}
}

// modelDatasetBody 用预览提供的样本 ID 与修订构造真实测试提交。
func modelDatasetBody(t *testing.T, response *httptest.ResponseRecorder, id string, index int) string {
	t.Helper()
	requireStatus(t, response, http.StatusOK)
	var preview dataset.Preview
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil || len(preview.Samples) <= index {
		t.Fatal("预览中缺少指定 Episode", response.Body.String(), err)
	}
	sample := preview.Samples[index]
	body, err := json.Marshal(modeltest.DatasetInput{
		EvidenceSelection:  dataset.EvidenceSelection{DatasetID: id, SampleID: sample.ID, Revision: sample.Revision, Camera: "observation.images.front"},
		TargetConnectionID: testResultRoot.ConnectionID,
		ConfirmedExternal:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// assertOldVersionsIneligible 直接写入退役契约夹具，验证旧目录及测试入口均不可见。
func assertOldVersionsIneligible(t *testing.T, routes http.Handler, manager *http.Cookie, db *gorm.DB, repository *store.ModelTestRepository, directory *store.OperatorDirectory, body string) {
	t.Helper()
	legacy := operator.Version{
		ID: "agent_legacy", Version: "1", Name: "旧 Episode 模型", Category: operator.ManagedAgentCategory, Source: "PLATFORM",
		Inputs:  map[string]operator.Port{"input": {DataType: "pi.lerobot.episode@1", Unit: "SAMPLE", Required: true}},
		Outputs: map[string]operator.Port{"output": {DataType: "pi.lerobot.quality@1", Unit: "SAMPLE", Required: true}},
	}
	public, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	row := entity.OperatorVersion{
		Project: domain.WorkspaceID, OperatorID: legacy.ID, Version: legacy.Version, Common: true, Public: public, CreatedAt: time.Now().UTC(),
	}
	if err := db.WithContext(t.Context()).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	path := operatorTestPath(legacy)
	requireStatus(t, accountCall(routes, http.MethodGet, path, manager, "", ""), http.StatusNotFound)
	requireStatus(t, keyedConsolePost(routes, path+"/tests", manager, consoleOrigin, legacy.ID, body), http.StatusNotFound)
	for _, fixture := range []entity.ModelTestRun{
		{ID: "legacy_queued", Status: modeltest.Queued, Phase: modeltest.Pending},
		{ID: "legacy_succeeded", Status: modeltest.Succeeded, Phase: modeltest.Posted, Result: json.RawMessage(`{}`)},
	} {
		fixture.Project = domain.WorkspaceID
		fixture.OperatorID = legacy.ID
		fixture.Version = legacy.Version
		fixture.CreatedBy = "manager"
		fixture.DatasetID = "recording"
		fixture.SampleID = "episode"
		fixture.InputRevision = "revision"
		fixture.CameraKey = "camera"
		fixture.SnapshotID = "snapshot"
		fixture.TargetConnectionID = "result"
		fixture.TargetBucket = "bucket"
		fixture.TargetPrefix = "results/"
		fixture.CreatedAt = time.Now().UTC().Add(-time.Hour)
		if err := db.WithContext(t.Context()).Create(&fixture).Error; err != nil {
			t.Fatal(err)
		}
	}
	identity := auth.Identity{ProjectID: domain.WorkspaceID, Subject: "manager"}
	if _, err := repository.Get(t.Context(), identity, legacy.ID, legacy.Version, "legacy_succeeded"); err == nil {
		t.Fatal("Get 不得读取退役版本的模型测试")
	}
	if rows, err := repository.Results(t.Context(), identity, "legacy_succeeded"); err != nil || len(rows) != 0 {
		t.Fatal("Results 不得读取退役版本的模型测试", err)
	}
	if claimed, err := repository.Claim(t.Context(), time.Minute); err != nil || claimed != nil {
		t.Fatal("Claim 不得领取退役版本的模型测试", err)
	}
	if err := directory.Activate(t.Context(), domain.WorkspaceID, legacy.ID, legacy.Version); err == nil {
		t.Fatal("退役 Episode 端口版本不得被开放")
	}
	api := keyedConsolePost(routes, "/internal/admin/operators", manager, consoleOrigin, "ordinary", `{"name":"普通 API","base_url":"https://api.example.test"}`)
	requireStatus(t, api, http.StatusCreated)
	ordinary := registeredVersion(t, api)
	path = operatorTestPath(ordinary)
	detail := accountCall(routes, http.MethodGet, path, manager, "", "")
	requireStatus(t, detail, http.StatusOK)
	var view modeltest.Detail
	if err := json.Unmarshal(detail.Body.Bytes(), &view); err != nil || view.TestEligible {
		t.Fatal("普通 API 算子不应具备模型测试资格", err)
	}
	assertOperatorAvailability(t, directory, ordinary, "UNAVAILABLE")
	requireStatus(t, keyedConsolePost(routes, path+"/tests", manager, consoleOrigin, ordinary.ID, body), http.StatusConflict)
	assertOperatorAvailability(t, directory, ordinary, "UNAVAILABLE")
}

// assertEvidenceCamera 对照固定修订两个机位的抽帧结果，确认实际派发与选中机位完全一致。
func assertEvidenceCamera(t *testing.T, accounts *account.AccountService, db *gorm.DB, data *dataset.OperatorTestData, id string, sent [][]byte) {
	t.Helper()
	ctx := t.Context()
	var run entity.ModelTestRun
	if err := db.WithContext(ctx).Where("project = ? AND id = ?", domain.WorkspaceID, id).Take(&run).Error; err != nil {
		t.Fatal(err)
	}
	identity, err := accounts.ResolveWorkspace(ctx, run.CreatedBy, run.Project)
	if err != nil {
		t.Fatal(err)
	}
	ctx = auth.WithIdentity(ctx, identity)
	selection := dataset.EvidenceSelection{DatasetID: run.DatasetID, SampleID: run.SampleID, Revision: run.InputRevision, Camera: run.CameraKey}
	front, err := data.ReadEvidence(ctx, selection, run.SnapshotID, nil)
	if err != nil {
		t.Fatal(err)
	}
	selection.Camera = "observation.images.wrist"
	wrist, err := data.ReadEvidence(ctx, selection, run.SnapshotID, nil)
	if err != nil || len(wrist.Frames) != len(front.Frames) || len(front.Frames) != len(sent) {
		t.Fatal("夹具必须有等长的两个机位", err)
	}
	for index, frame := range front.Frames {
		if !bytes.Equal(sent[index], frame.JPEG) || bytes.Equal(sent[index], wrist.Frames[index].JPEG) {
			t.Fatal("实际派发必须仅来自确认机位")
		}
	}
}

// assertSDKOutput 从模拟存储持久字节重新组装目录，独立用 SDK 核对结果与源轨迹和机位。
func assertSDKOutput(t *testing.T, storage *isolatedModelStorage, result modeltest.View, sourceID string, episode, sourceCount int) {
	t.Helper()
	root := t.TempDir()
	var found bool
	for key, body := range storage.bodies {
		relative, ok := strings.CutPrefix(key, testResultRoot.Prefix+kodo.TestDirectory+result.ID+"/")
		if !ok {
			continue
		}
		_, name, ok := strings.Cut(relative, "/")
		if !ok {
			t.Fatal("缺少隔离租约目录")
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		found = true
	}
	if !found {
		t.Fatal("结果区缺少已提交录制")
	}
	body, err := os.ReadFile(filepath.Join(root, lineagePath))
	if err != nil {
		t.Fatal(err)
	}
	var lineage struct {
		Schema        int                      `json:"schema_version"`
		Source        dataset.DatasetReference `json:"source"`
		Target        dataset.DatasetReference `json:"target"`
		Episode       int                      `json:"source_episode_index"`
		TargetEpisode *int                     `json:"target_episode_index"`
		Label         string                   `json:"label"`
		Camera        string                   `json:"evidence_camera"`
		Operator      string                   `json:"operator_id"`
		Version       string                   `json:"operator_version"`
		Revision      string                   `json:"source_sample_revision"`
	}
	if err := json.Unmarshal(body, &lineage); err != nil || lineage.Schema != 1 || lineage.Source.DatasetID != sourceID || lineage.Source.SnapshotID == "" || lineage.Source.EpisodeCount != sourceCount || lineage.Target != *result.Output || lineage.Episode != episode || lineage.TargetEpisode == nil || *lineage.TargetEpisode != 0 || lineage.Label != "success" || lineage.Camera != "observation.images.front" || lineage.Operator != result.OperatorID || lineage.Version != result.Version || lineage.Revision == "" {
		t.Fatal("结果溯源与提交回执不一致", err)
	}
	const verify = `
import sys
from importlib.metadata import version
from pathlib import Path
import torch
from lerobot.datasets.lerobot_dataset import LeRobotDataset
assert version('lerobot') == '0.4.4'
a = LeRobotDataset('pilas/source', root=Path(sys.argv[1]), video_backend='pyav', download_videos=False)
b = LeRobotDataset('pilas/result', root=Path(sys.argv[2]), video_backend='pyav', download_videos=False)
selected = a.meta.episodes[int(sys.argv[3])]
start, end = selected['dataset_from_index'], selected['dataset_to_index']
assert b.num_episodes == 1 and len(b) == end - start
for i in range(len(b)):
    x, y = a[start + i], b[i]
    assert x['task'] == y['task'] and y['episode_index'].item() == 0 and y['frame_index'].item() == i
    for key in ('action', 'observation.state'):
        assert torch.equal(x[key], y[key])
    for key in ('observation.images.front', 'observation.images.wrist'):
        assert torch.mean(torch.abs(x[key] - y[key])) < 0.05
`
	// 第二次测试输入的 Episode 0 来自原始录制的 Episode 1。
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-c", verify, "../../data/input/project1", root, "1")
	cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "HF_DATASETS_OFFLINE=1", "OMP_NUM_THREADS=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("官方 SDK 无法独立回读存储对象：%v %s", err, out)
	}
}

// claimInterruptedModelTest 固定上游检查点和过期租约，模拟没有机会清理的进程中断。
func claimInterruptedModelTest(t *testing.T, db *gorm.DB, repo *store.ModelTestRepository, id, phase string) {
	t.Helper()
	ctx := t.Context()
	run, err := repo.Claim(ctx, time.Minute)
	if err != nil || run == nil || run.ID != id {
		t.Fatal("未领取预期的模型测试", err)
	}
	if err := repo.StartCreate(ctx, run, "revision_test"); err != nil {
		t.Fatal(err)
	}
	if phase != modeltest.Creating {
		if err := repo.Bind(ctx, run, "session_test"); err != nil {
			t.Fatal(err)
		}
		if err := repo.StartSend(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	if phase == modeltest.Writing {
		if err := repo.SaveMessage(ctx, run, "message_test"); err != nil {
			t.Fatal(err)
		}
		if err := repo.StartWrite(ctx, run, "success"); err != nil {
			t.Fatal(err)
		}
	}
	changed := db.WithContext(ctx).Model(&entity.ModelTestRun{}).Where("project = ? AND id = ? AND lease_token = ?", domain.WorkspaceID, id, run.LeaseToken).
		UpdateColumn("lease_until", time.Unix(0, 0).UTC())
	if changed.Error != nil || changed.RowsAffected != 1 {
		t.Fatal("无法模拟过期租约", changed.Error)
	}
	if err := repo.Finish(ctx, *run, nil, "FORBIDDEN"); err == nil {
		t.Fatal("失去租约的旧 worker 不能结算")
	}
}

// assertModelSuccess 只接受发布了可解析隔离引用的成功回执。
func assertModelSuccess(t *testing.T, result modeltest.View) {
	t.Helper()
	if result.Status != modeltest.Succeeded || result.Label != "success" || result.Output == nil || result.Output.DatasetID != result.ID || result.Output.SnapshotID == "" || result.Output.Format != dataset.LeRobotV3 || result.Output.EpisodeCount != 1 {
		t.Fatalf("预期成功发布一个隔离 Episode，实际 %+v，错误 %v", result, result.Failure)
	}
}

// assertModelFailure 拒绝失败回执泄露可复用数据集引用。
func assertModelFailure(t *testing.T, result modeltest.View, code string) {
	t.Helper()
	if result.Status != modeltest.Failed || result.Output != nil || result.Failure == nil || result.Failure.Code != code {
		t.Fatalf("预期失败 %s 且无输出，实际 %+v，错误 %v", code, result, result.Failure)
	}
}

// decodeModelTest 检查回执没有携带对象位置和上游私有字段。
func decodeModelTest(t *testing.T, response *httptest.ResponseRecorder, status int) modeltest.View {
	t.Helper()
	requireStatus(t, response, status)
	var result modeltest.View
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.ID == "" {
		t.Fatal("无效测试回执", err)
	}
	for _, private := range []string{"session_test", "message_test", "测试提示词", "env_selected", "results/", "_operator_tests"} {
		if strings.Contains(response.Body.String(), private) {
			t.Fatal("测试响应暴露私有字段")
		}
	}
	return result
}
