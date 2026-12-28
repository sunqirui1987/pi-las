// 本文件通过控制台路由和真实 PostgreSQL 验证工作流运行；录制对象由显式替身提供。
package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
	"gorm.io/gorm"
)

const consoleWorkflows = "/internal/workflows"

// workflowFixture 允许重建运行服务，以新的实例继续处理数据库中的检查点。
func workflowFixture(t *testing.T, db *gorm.DB, objects dataset.Storage, enabled bool) (http.Handler, *workflow.RunService, *operatortask.TaskService) {
	t.Helper()
	var runs *workflow.RunService
	// 回执、任务、输入绑定和结果必须使用装配传入的同一事务实例。
	build := func(
		database *store.Database,
		catalog *operator.TaskCatalog,
		tasks *operatortask.TaskService,
		datasets *dataset.DatasetService,
		accounts *account.AccountService,
		receipts *store.ReceiptRepository,
	) *handler.WorkflowHandler {
		nodes := worknode.NewService(db, catalog, tasks)
		flows := workflow.NewService(db, nodes)
		repo := store.NewWorkflowRunRepository(database)
		runs = workflow.NewRunService(flows, datasets, accounts, repo, tasks)
		return handler.NewWorkflowHandler(flows, nodes, runs, receipts, enabled)
	}
	routes, tasks, _ := assembleRoutesWithWorkflows(t, db, objects, modelconnection.NewHTTPClient(), net.DefaultResolver, build)
	return routes, runs, tasks
}

// workflowResponse 解码真实响应，只在测试失败时报告协议错误。
func workflowResponse[T any](t *testing.T, response *httptest.ResponseRecorder, status int) T {
	t.Helper()
	requireStatus(t, response, status)
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatalf("无法解析控制台响应：%v", err)
	}
	return value
}

// workflowRecording 登记可供两个 Episode 运行的录制与共享目录授权。
func workflowRecording(t *testing.T, db *gorm.DB, routes http.Handler) string {
	t.Helper()
	grants, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	grant := kodo.Connection{
		WorkspaceID: domain.WorkspaceID,
		Location:    datasetRoot,
		Purpose:     storage.Recording,
		AccessKey:   "fixture-ak",
		SecretKey:   "fixture-sk",
	}
	if err := grants.Save(t.Context(), grant, true); err != nil {
		t.Fatal(err)
	}
	location := datasetRoot
	location.Prefix += "episodes/"
	registration := directoryCheckForm{Location: location}
	check := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", testDatasetJSON(t, registration))
	revision := workflowResponse[dataset.DirectoryCheck](t, check, http.StatusOK).Revision
	input := dataset.DirectoryImport{Name: "工作流录制夹具", Location: &location, Revision: revision}
	response := call(routes, http.MethodPost, consoleDatasets, consoleToken, consoleOrigin, "recording", testDatasetJSON(t, input))
	id := workflowResponse[dataset.Dataset](t, response, http.StatusCreated).ID
	if id == "" {
		t.Fatal("目录登记缺少数据集编号")
	}
	return id
}

// publishFixtureWorkflow 创建精确版本，并独立发布一个后续版本。
func publishFixtureWorkflow(t *testing.T, routes http.Handler, tasks *operatortask.TaskService) string {
	t.Helper()
	taskReceipt(t, submitOperator(routes, testOperators, consoleToken, "qualify", helloTask, robot, false), http.StatusAccepted, "PENDING")
	runOperatorStep(t, t.Context(), tasks)
	change := workflow.Change{
		Name:    "录制标注 v1",
		Publish: true,
		Graph: workflow.Graph{
			Nodes: []workflow.Node{{ID: "greet", Ref: worknode.Ref{ID: "system:hello_world", Version: 1}}},
			Edges: []workflow.Edge{{From: "input", To: "greet"}, {From: "greet", To: "output"}},
		},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	first := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	if first.ID == "" || first.Latest != 1 {
		t.Fatal("首次发布应生成版本 1")
	}
	change.Name = "录制标注 v2"
	change.Revision = first.Revision
	response := call(routes, http.MethodPut, consoleWorkflows+"/"+first.ID, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	if workflowResponse[workflow.Detail](t, response, http.StatusOK).Latest != 2 {
		t.Fatal("第二次发布应生成版本 2")
	}
	return first.ID
}

// workflowProgress 推进一个检查点，不绕过后台领取条件。
func workflowProgress(t *testing.T, ctx context.Context, runs *workflow.RunService) {
	t.Helper()
	if err := runs.ProcessOne(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestWorkflowRunRecovery 验证关停边界、并发受理、租约接管、结果发布和共享数据集回读。
func TestWorkflowRunRecovery(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	objects := newEpisodeStorage(t)
	routes, runs, tasks := workflowFixture(t, db, objects, true)
	flowID := publishFixtureWorkflow(t, routes, tasks)
	var logs bytes.Buffer
	logger := logging.New(&logs)
	ctx := logging.WithLogger(t.Context(), logger)
	loggedRoutes := routes
	routes = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loggedRoutes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	input := workflow.RunRequest{Version: 1, DatasetID: workflowRecording(t, db, routes)}
	path := consoleWorkflows + "/" + flowID + "/runs"
	body := testDatasetJSON(t, input)
	disabled, _, _ := workflowFixture(t, db, objects, false)
	requireStatus(t, call(disabled, http.MethodPost, path, consoleToken, consoleOrigin, "off", body), http.StatusMethodNotAllowed)
	requireStatus(t, call(routes, http.MethodPost, path, publicToken, consoleOrigin, "bearer", body), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, "https://outside.example.test", "origin", body), http.StatusForbidden)
	responses := parallelCalls(6, func(_ int) *httptest.ResponseRecorder {
		return call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "shared-key", body)
	})
	first := responses[0]
	accepted := workflowResponse[workflow.RunView](t, first, http.StatusAccepted)
	if accepted.ID == "" || accepted.Status != "PENDING" || accepted.Version != 1 {
		t.Fatal("受理必须固定到请求的 v1")
	}
	for _, response := range responses[1:] {
		requireStatus(t, response, http.StatusAccepted)
		if !bytes.Equal(first.Body.Bytes(), response.Body.Bytes()) {
			t.Fatal("并发同参请求没有重放原回执")
		}
	}
	otherVersion := testDatasetJSON(t, workflow.RunRequest{Version: 2, DatasetID: input.DatasetID})
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "shared-key", otherVersion), http.StatusConflict)
	other := workflowOtherMember(t, db)
	runURL := path + "/" + accepted.ID
	requireStatus(t, accountCall(routes, http.MethodGet, runURL, other, "", ""), http.StatusNotFound)
	list := workflowResponse[struct{ Items []workflow.RunView }](t, accountCall(routes, http.MethodGet, path, other, "", ""), http.StatusOK)
	if len(list.Items) != 0 {
		t.Fatal("其他成员不能列出原发起人回执")
	}

	workflowProgress(t, ctx, runs)
	repo := store.NewWorkflowRunRepository(store.NewDatabase(db))
	row, err := repo.Claim(ctx, domain.WorkspaceID, time.Minute)
	if err != nil || row == nil {
		t.Fatalf("未领取已派发的工作流：%v", err)
	}
	linked := false
	for _, response := range responses {
		if row.RequestID == response.Header().Get(handler.RequestIDHeader) {
			linked = true
			break
		}
	}
	if row.RequestID == "" || !linked {
		t.Fatal("后台请求编号必须关联到首次成功提交的 HTTP 请求")
	}
	steps, err := repo.Work(ctx, *row)
	if err != nil || len(steps) != 2 || steps[0].TaskID == nil {
		t.Fatalf("受理 Episode 后未保存原任务编号：%v", err)
	}
	originalTask := *steps[0].TaskID
	expired := db.WithContext(ctx).Model(&entity.WorkflowRun{}).
		Where("workspace_id = ? AND id = ? AND subject = ? AND lease = ? AND status = ?", row.WorkspaceID, row.ID, row.Subject, row.Lease, row.Status).
		Update("next_at", time.Now().Add(-time.Second))
	if expired.Error != nil || expired.RowsAffected != 1 {
		t.Fatal("未能在隔离库模拟租约到期")
	}
	runOperatorStep(t, ctx, tasks)
	_, restarted, restartedTasks := workflowFixture(t, db, objects, true)
	workflowProgress(t, ctx, restarted)
	var problem *domain.Error
	err = repo.Advance(ctx, *row, func(context.Context, *entity.WorkflowRun) error {
		t.Error("已过期的租约进入了写入回调")
		return nil
	})
	if !errors.As(err, &problem) || problem.Code != "WORKFLOW_LEASE_LOST" {
		t.Fatalf("接管后旧租约未被拒绝：%v", err)
	}
	steps, err = repo.Work(ctx, *row)
	if err != nil || steps[0].TaskID == nil || *steps[0].TaskID != originalTask || steps[0].Status != "COMPLETED" {
		t.Fatalf("接管没有沿用原来的步骤任务：%v", err)
	}
	workflowProgress(t, ctx, restarted)
	runOperatorStep(t, ctx, restartedTasks)
	workflowProgress(t, ctx, restarted)
	workflowProgress(t, ctx, restarted)
	finished := workflowResponse[workflow.RunView](t, call(disabled, http.MethodGet, runURL, consoleToken, "", "", ""), http.StatusOK)
	if finished.Status != "COMPLETED" || finished.Version != 1 || finished.ResultID == "" || finished.EndedAt == nil {
		t.Fatal("成功回执没有提交固定版本与结果数据集")
	}
	var count int64
	err = db.WithContext(ctx).Model(&entity.OperatorTask{}).Where("workspace_id = ? AND purpose = ?", domain.WorkspaceID, "workflow").Count(&count).Error
	if err != nil || count != 2 {
		t.Fatalf("每条 Episode 只能创建一次内部任务，实际 %d：%v", count, err)
	}
	requireStatus(t, pollOperator(routes, memberOperators, consoleToken, helloTask, originalTask), http.StatusNotFound)
	previewURL := consoleDatasets + "/" + finished.ResultID + "/preview"
	preview := workflowResponse[dataset.Preview](t, accountCall(routes, http.MethodGet, previewURL, other, "", ""), http.StatusOK)
	if len(preview.Samples) != 2 || len(preview.Samples[0].Annotations) != 1 || preview.Samples[0].Annotations[0].Text != "Hello, 0!" {
		t.Fatal("共享结果没有保留对应该 Episode 的文本标注")
	}
	logText := logs.String()
	for _, field := range []string{row.RequestID, accepted.ID, originalTask, finished.ResultID, "workflow.completed"} {
		if field == "" || !strings.Contains(logText, field) {
			t.Fatal("编排运行日志缺少受理、任务和结果之间的关联")
		}
	}
	for _, secret := range []string{consoleToken, datasetRoot.Prefix, "Hello, 0!", "fixture-sk"} {
		if strings.Contains(logText, secret) {
			t.Fatal("运行日志包含录制或凭证数据")
		}
	}

	// 结果可作下一次输入；原录制在子步骤结束后变化时不得发布新结果。
	input.DatasetID = finished.ResultID
	next := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "use-result", testDatasetJSON(t, input))
	nextRun := workflowResponse[workflow.RunView](t, next, http.StatusAccepted)
	for range 2 {
		workflowProgress(t, ctx, restarted)
		runOperatorStep(t, ctx, restartedTasks)
		workflowProgress(t, ctx, restarted)
	}
	for i, object := range objects.objects {
		if strings.HasSuffix(object.Key, "meta/info.json") {
			objects.objects[i].PutTime++
		}
	}
	workflowProgress(t, ctx, restarted)
	failed := workflowResponse[workflow.RunView](t, call(routes, http.MethodGet, path+"/"+nextRun.ID, consoleToken, "", "", ""), http.StatusOK)
	if failed.Status != "FAILED" || failed.Code != "INPUT_REVISION_CHANGED" || failed.ResultID != "" {
		t.Fatalf("输入修订变化应结算失败且没有输出，实际 %s/%s", failed.Status, failed.Code)
	}
	if !strings.Contains(logs.String(), "workflow.failed") || !strings.Contains(logs.String(), failed.Code) {
		t.Fatal("失败日志缺少录制修订变化这一诊断原因")
	}
	err = db.WithContext(ctx).Model(&entity.DatasetResult{}).Where("workspace_id = ?", domain.WorkspaceID).Count(&count).Error
	if err != nil || count != 1 {
		t.Fatalf("失败运行不应登记新结果，实际 %d：%v", count, err)
	}
}

// workflowOtherMember 发放夹具中的第二个会话，复用真实 Cookie 认证路径。
func workflowOtherMember(t *testing.T, db *gorm.DB) *http.Cookie {
	t.Helper()
	const token = "9876543210abcdef9876543210abcdef9876543210abcdef9876543210abcdef"
	result := db.WithContext(t.Context()).Model(&entity.User{}).Where("id = ? AND role = ?", "beta", account.User).
		Updates(map[string]any{"auth_key": digest(token), "auth_expires_at": time.Now().Add(time.Hour)})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("无法在隔离库设置第二个测试会话")
	}
	return &http.Cookie{Name: auth.SessionCookie, Value: token}
}
