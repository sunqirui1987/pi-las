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
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
	"gorm.io/gorm"
)

const consoleWorkflows = "/internal/workflows"

// workflowFixture 允许重建运行服务，以新的实例继续处理数据库中的检查点。
func workflowFixture(t *testing.T, db *gorm.DB, objects dataset.Storage) (http.Handler, *taskqueue.Pool) {
	t.Helper()
	return workflowPoolFixture(t, db, objects, 1)
}

// workflowPoolFixture 装配两类任务共用的执行池，允许显式注册并发测试算子。
func workflowPoolFixture(t *testing.T, db *gorm.DB, objects dataset.Storage, concurrency int, extras ...operator.Registration) (http.Handler, *taskqueue.Pool) {
	t.Helper()
	return assembleRoutesWithWorkflows(t, db, objects, modelconnection.NewHTTPClient(), net.DefaultResolver, concurrency, extras...)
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

// saveFixtureWorkflow 只保存工作流，工作节点不依赖独立在线测试记录。
func saveFixtureWorkflow(t *testing.T, routes http.Handler) workflow.Detail {
	t.Helper()
	change := workflow.Change{
		Name: "录制标注",
		Graph: graph.Canvas{
			Nodes: []graph.Node{{ID: "greet", Ref: worknode.Ref{ID: "system:" + greetingTask, Version: 1}}},
			Edges: []graph.Edge{{From: "input", To: "greet"}, {From: "greet", To: "output"}},
		},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	return workflowResponse[workflow.Detail](t, created, http.StatusCreated)
}

// TestWorkflowRunRecovery 验证默认提交入口的权限、并发受理、租约接管、结果发布和共享数据集回读。
func TestWorkflowRunRecovery(t *testing.T) {
	db := newMemberTestDatabase(t)
	objects := newEpisodeStorage(t)
	routes, pool := workflowFixture(t, db, objects)
	flow := saveFixtureWorkflow(t, routes)
	flowID := flow.ID
	var logs bytes.Buffer
	logger := logging.New(&logs)
	ctx := logging.WithLogger(t.Context(), logger)
	loggedRoutes := routes
	routes = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loggedRoutes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	path := consoleWorkflows + "/" + flowID + "/runs"
	body := testDatasetJSON(t, input)
	requireStatus(t, call(routes, http.MethodPost, path, "", consoleOrigin, "anonymous", body), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, path, publicToken, consoleOrigin, "bearer", body), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, "https://outside.example.test", "origin", body), http.StatusForbidden)
	responses := parallelCalls(6, func(_ int) *httptest.ResponseRecorder {
		return call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "shared-key", body)
	})
	first := responses[0]
	accepted := workflowResponse[flowrun.View](t, first, http.StatusAccepted)
	if accepted.ID == "" || accepted.Status != "PENDING" || accepted.Version != 1 {
		t.Fatal("首次受理必须写入快照和排队回执")
	}
	for _, response := range responses[1:] {
		requireStatus(t, response, http.StatusAccepted)
		if !bytes.Equal(first.Body.Bytes(), response.Body.Bytes()) {
			t.Fatal("并发同参请求没有重放原回执")
		}
	}
	updated := workflow.Change{Name: "录制标注已更新", Revision: flow.Revision, Graph: flow.Graph}
	response := call(routes, http.MethodPut, consoleWorkflows+"/"+flowID, consoleToken, consoleOrigin, "", testDatasetJSON(t, updated))
	latest := workflowResponse[workflow.Detail](t, response, http.StatusOK)
	newRevision := testDatasetJSON(t, flowrun.Request{Revision: latest.Revision, DatasetID: input.DatasetID})
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "shared-key", newRevision), http.StatusConflict)
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "stale-revision", body), http.StatusConflict)
	replayed := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "shared-key", body)
	requireStatus(t, replayed, http.StatusAccepted)
	if !bytes.Equal(first.Body.Bytes(), replayed.Body.Bytes()) {
		t.Fatal("更新定义后仍须重放原快照的受理回执")
	}
	other := workflowOtherMember(t, db)
	shared := workflowResponse[workflow.Detail](t, accountCall(routes, http.MethodGet, consoleWorkflows+"/"+flowID, other, "", ""), http.StatusOK)
	if shared.Revision != latest.Revision || shared.Name != latest.Name {
		t.Fatal("其他成员应读取最新保存的共享定义")
	}
	runURL := path + "/" + accepted.ID
	requireDirectoryRunStatus(t, call(routes, http.MethodGet, consoleWorkflows, consoleToken, "", "", ""), flowID, "PENDING")
	requireDirectoryRunStatus(t, accountCall(routes, http.MethodGet, consoleWorkflows, other, "", ""), flowID, "")
	requireStatus(t, accountCall(routes, http.MethodGet, runURL, other, "", ""), http.StatusNotFound)
	list := workflowResponse[struct{ Items []flowrun.View }](t, accountCall(routes, http.MethodGet, path, other, "", ""), http.StatusOK)
	if len(list.Items) != 0 {
		t.Fatal("其他成员不能列出原发起人回执")
	}

	runQueuedStep(t, ctx, pool)
	database := store.NewDatabase(db)
	repo := store.NewWorkflowRunRepository(database)
	// 让编排队首先被领取，模拟 worker 在读取检查点后中断。
	err := db.WithContext(ctx).Model(&entity.WorkflowRun{}).
		Where("workspace_id = ? AND id = ?", domain.WorkspaceID, accepted.ID).
		Update("next_at", time.Now().Add(-time.Second)).Error
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.NewTaskQueueRepository(database).Claim(ctx, domain.WorkspaceID)
	row := claimed.Workflow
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
	// 编排租约存续时，另一次领取只处理已关联的子任务。
	runQueuedStep(t, ctx, pool)
	expired := db.WithContext(ctx).Model(&entity.WorkflowRun{}).
		Where("workspace_id = ? AND id = ? AND subject = ? AND lease = ? AND status = ?", row.WorkspaceID, row.ID, row.Subject, row.Lease, row.Status).
		Update("next_at", time.Now().Add(-time.Second))
	if expired.Error != nil || expired.RowsAffected != 1 {
		t.Fatal("未能在临时测试 schema 模拟租约到期")
	}
	_, restarted := workflowFixture(t, db, objects)
	runQueuedStep(t, ctx, restarted)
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
	for range 4 {
		runQueuedStep(t, ctx, restarted)
	}
	finished := workflowResponse[flowrun.View](t, call(routes, http.MethodGet, runURL, consoleToken, "", "", ""), http.StatusOK)
	if finished.Status != "COMPLETED" || finished.Version != 1 || finished.ResultID == "" || finished.EndedAt == nil {
		t.Fatal("成功回执没有提交固定版本与结果数据集")
	}
	requireDirectoryRunStatus(t, call(routes, http.MethodGet, consoleWorkflows, consoleToken, "", "", ""), flowID, "COMPLETED")
	var count int64
	err = db.WithContext(ctx).Model(&entity.OperatorTask{}).Where("workspace_id = ? AND purpose = ?", domain.WorkspaceID, "workflow").Count(&count).Error
	if err != nil || count != 2 {
		t.Fatalf("每条 Episode 只能创建一次内部任务，实际 %d：%v", count, err)
	}
	requireStatus(t, pollOperator(routes, memberOperators, consoleToken, greetingTask, originalTask), http.StatusNotFound)
	var snapshot entity.WorkflowRelease
	err = db.WithContext(ctx).Where("workspace_id = ? AND workflow_id = ? AND version = ?", domain.WorkspaceID, flowID, finished.Version).Take(&snapshot).Error
	if err != nil || snapshot.Name != flow.Name {
		t.Fatalf("运行结算必须保留受理前的定义名：%v", err)
	}
	previewURL := consoleDatasets + "/" + finished.ResultID + "/preview"
	preview := workflowResponse[dataset.Preview](t, accountCall(routes, http.MethodGet, previewURL, other, "", ""), http.StatusOK)
	if len(preview.Samples) != 2 || len(preview.Samples[0].Annotations) != 1 || preview.Samples[0].Annotations[0].Text != "Hello, 0!" {
		t.Fatal("共享结果没有保留对应该 Episode 的文本标注")
	}
	logText := logs.String()
	if strings.Contains(logText, `"route":"GET /internal/workflows"`) || strings.Contains(logText, "workflow.claimed") {
		t.Fatal("默认日志不应输出成功的工作流目录刷新或例行领取")
	}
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
	input.Revision = latest.Revision
	next := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "use-result", testDatasetJSON(t, input))
	nextRun := workflowResponse[flowrun.View](t, next, http.StatusAccepted)
	for range 2 {
		for range 3 {
			runQueuedStep(t, ctx, restarted)
		}
	}
	for i, object := range objects.objects {
		if strings.HasSuffix(object.Key, "meta/info.json") {
			objects.objects[i].PutTime++
		}
	}
	runQueuedStep(t, ctx, restarted)
	failed := workflowResponse[flowrun.View](t, call(routes, http.MethodGet, path+"/"+nextRun.ID, consoleToken, "", "", ""), http.StatusOK)
	if failed.Status != "FAILED" || failed.Code != "INPUT_REVISION_CHANGED" || failed.ResultID != "" {
		t.Fatalf("输入修订变化应结算失败且没有输出，实际 %s/%s", failed.Status, failed.Code)
	}
	if !strings.Contains(logs.String(), "workflow.failed") || !strings.Contains(logs.String(), failed.Code) {
		t.Fatal("失败日志缺少录制修订变化这一诊断原因")
	}
	latestAt := requireDirectoryRunStatus(t, call(routes, http.MethodGet, consoleWorkflows, consoleToken, "", "", ""), flowID, "FAILED")
	if !latestAt.Equal(failed.StartedAt) {
		t.Fatal("最近运行时间和状态必须来自同一条本人回执")
	}
	requireDirectoryRunStatus(t, accountCall(routes, http.MethodGet, consoleWorkflows, other, "", ""), flowID, "")
	err = db.WithContext(ctx).Model(&entity.DatasetVersion{}).Where("workspace_id = ?", domain.WorkspaceID).Count(&count).Error
	if err != nil || count != 1 {
		t.Fatalf("失败运行不应登记新结果，实际 %d：%v", count, err)
	}
	requireStatus(t, call(routes, http.MethodDelete, consoleWorkflows+"/"+flowID, consoleToken, consoleOrigin, "", ""), http.StatusNoContent)
	requireStatus(t, call(routes, http.MethodGet, path+"/"+nextRun.ID, consoleToken, "", "", ""), http.StatusOK)
}

// requireDirectoryRunStatus 校验目录只投影指定发起人的最近运行，返回对应的发起时间。
func requireDirectoryRunStatus(t *testing.T, response *httptest.ResponseRecorder, flowID, status string) time.Time {
	t.Helper()
	items := workflowResponse[struct{ Items []workflow.DirectoryItem }](t, response, http.StatusOK).Items
	for _, item := range items {
		if item.ID == flowID {
			if item.LastRunStatus != status {
				t.Fatalf("最近运行状态为 %q，应为 %q", item.LastRunStatus, status)
			}
			if (status == "") != item.LastRunAt.IsZero() {
				t.Fatal("只有本人发起过运行才应返回时间")
			}
			return item.LastRunAt
		}
	}
	t.Fatal("目录没有可见的工作流")
	return time.Time{}
}

// workflowOtherMember 发放夹具中的第二个会话，复用真实 Cookie 认证路径。
func workflowOtherMember(t *testing.T, db *gorm.DB) *http.Cookie {
	t.Helper()
	const token = "9876543210abcdef9876543210abcdef9876543210abcdef9876543210abcdef"
	result := db.WithContext(t.Context()).Model(&entity.User{}).Where("id = ? AND role = ?", "beta", account.Member).
		Updates(map[string]any{"auth_key": digest(token), "auth_expires_at": time.Now().Add(time.Hour)})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("无法在临时测试 schema 设置第二个测试会话")
	}
	return &http.Cookie{Name: auth.SessionCookie, Value: token}
}
