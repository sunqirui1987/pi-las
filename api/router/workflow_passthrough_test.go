// 本文件通过真实路由和 PostgreSQL 验证数据集直连，不调用算子或外部模型。
package router_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
)

// TestWorkflowDatasetPassthrough 验证固定修订输出，以及删除定义和结果后的回执与恢复能力。
func TestWorkflowDatasetPassthrough(t *testing.T) {
	db := newMemberTestDatabase(t)
	objects := newEpisodeStorage(t)
	routes, _ := workflowFixture(t, db, objects)
	var events bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&events))
	change := workflow.Change{Name: "数据集直连"}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	input := workflowRecording(t, db, routes)
	path := consoleWorkflows + "/" + flow.ID
	runs := path + "/runs"
	incomplete := testDatasetJSON(t, flowrun.Request{Revision: flow.Revision, DatasetID: input})
	requireStatus(t, call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "incomplete", incomplete), http.StatusUnprocessableEntity)

	change.Revision = flow.Revision
	change.Graph.Edges = []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}
	saved := call(routes, http.MethodPut, path, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow = workflowResponse[workflow.Detail](t, saved, http.StatusOK)
	body := testDatasetJSON(t, flowrun.Request{Revision: flow.Revision, DatasetID: input})
	response := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "passthrough", body)
	accepted := workflowResponse[flowrun.View](t, response, http.StatusAccepted)
	if accepted.ID == "" || accepted.Status != "PENDING" || len(accepted.Steps) != 0 {
		t.Fatal("直连应持久化一个无需子步骤的待处理回执")
	}
	replay := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "passthrough", body)
	requireStatus(t, replay, http.StatusAccepted)
	if !bytes.Equal(response.Body.Bytes(), replay.Body.Bytes()) {
		t.Fatal("同参重试未返回原回执")
	}
	other := workflowOtherMember(t, db)
	requireStatus(t, accountCall(routes, http.MethodGet, runs+"/"+accepted.ID, other, "", ""), http.StatusNotFound)

	// 在新建执行池中结算，确保执行只依赖已持久化的输入。
	_, restarted := workflowFixture(t, db, objects)
	runQueuedStep(t, ctx, restarted)
	result := call(routes, http.MethodGet, runs+"/"+accepted.ID, consoleToken, "", "", "")
	finished := workflowResponse[flowrun.View](t, result, http.StatusOK)
	if finished.Status != "COMPLETED" || finished.ResultID == "" || finished.ResultID == input || len(finished.Steps) != 0 {
		t.Fatalf("直连结算应生成独立结果且没有子步骤，实际 %s/%s", finished.Status, finished.Code)
	}
	previewURL := consoleDatasets + "/" + finished.ResultID + "/preview"
	preview := workflowResponse[dataset.Preview](t, accountCall(routes, http.MethodGet, previewURL, other, "", ""), http.StatusOK)
	if len(preview.Samples) != 2 {
		t.Fatal("共享直连结果没有保留全部 Episode")
	}
	listed := workflowResponse[struct{ Items []dataset.Dataset }](t, accountCall(routes, http.MethodGet, consoleDatasets+"?q="+finished.ResultID, other, "", ""), http.StatusOK)
	if len(listed.Items) != 1 || !listed.Items[0].IsResult {
		t.Fatal("目录应标记固定结果数据集")
	}

	second := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "changed-source", body)
	queued := workflowResponse[flowrun.View](t, second, http.StatusAccepted)
	directory := call(routes, http.MethodGet, consoleWorkflows, consoleToken, "", "", "")
	items := workflowResponse[struct{ Items []workflow.DirectoryItem }](t, directory, http.StatusOK).Items
	if len(items) != 1 || items[0].ID != flow.ID {
		t.Fatal("已有快照的共享工作流应保留在目录")
	}
	requireStatus(t, call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "", ""), http.StatusNoContent)
	directory = call(routes, http.MethodGet, consoleWorkflows, consoleToken, "", "", "")
	if len(workflowResponse[struct{ Items []workflow.DirectoryItem }](t, directory, http.StatusOK).Items) != 0 {
		t.Fatal("已删除的工作流应从目录移除")
	}
	change.Revision = flow.Revision
	requireStatus(t, call(routes, http.MethodPut, path, consoleToken, consoleOrigin, "", testDatasetJSON(t, change)), http.StatusNotFound)
	replay = call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "passthrough", body)
	requireStatus(t, replay, http.StatusAccepted)
	if !bytes.Equal(response.Body.Bytes(), replay.Body.Bytes()) {
		t.Fatal("删除定义后应重放原幂等回执")
	}
	requireStatus(t, accountCall(routes, http.MethodGet, runs+"/"+accepted.ID, other, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(routes, http.MethodGet, previewURL, other, "", ""), http.StatusOK)

	for i, object := range objects.objects {
		if strings.HasSuffix(object.Key, "meta/info.json") {
			objects.objects[i].PutTime++
		}
	}
	runQueuedStep(t, ctx, restarted)
	result = call(routes, http.MethodGet, runs+"/"+queued.ID, consoleToken, "", "", "")
	failed := workflowResponse[flowrun.View](t, result, http.StatusOK)
	if failed.Status != "FAILED" || failed.Code != "INPUT_REVISION_CHANGED" || failed.ResultID != "" {
		t.Fatalf("输入修订变化时不能发布结果，实际 %s/%s", failed.Status, failed.Code)
	}
	resultPath := consoleDatasets + "/" + finished.ResultID
	// deleteResult 使用成员的登录 AuthKey 和幂等键，避免将会话误作客户令牌。
	deleteResult := func(handler http.Handler, origin, key string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodDelete, resultPath, nil)
		request.Header.Set("Origin", origin)
		request.Header.Set("Idempotency-Key", key)
		request.Header.Set("Authorization", "Bearer "+other)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	requireStatus(t, call(routes, http.MethodDelete, resultPath, publicToken, consoleOrigin, "delete-result", ""), http.StatusUnauthorized)
	requireStatus(t, deleteResult(routes, "https://outside.example.test", "delete-result"), http.StatusForbidden)
	var deleteEvents bytes.Buffer
	logger := logging.New(&deleteEvents)
	observed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	responses := parallelCalls(2, func(index int) *httptest.ResponseRecorder {
		if index == 0 {
			return deleteResult(observed, consoleOrigin, "delete-result")
		}
		return deleteResult(routes, consoleOrigin, "delete-result")
	})
	deleted := responses[0]
	requireDatasetReceipt(t, deleted, finished.ResultID)
	requireDatasetReceipt(t, responses[1], finished.ResultID)
	requireStatus(t, deleteResult(routes, consoleOrigin, "second-delete"), http.StatusNotFound)
	requireStatus(t, accountCall(routes, http.MethodGet, previewURL, other, "", ""), http.StatusNotFound)
	listed = workflowResponse[struct{ Items []dataset.Dataset }](t, accountCall(routes, http.MethodGet, consoleDatasets+"?q="+finished.ResultID, other, "", ""), http.StatusOK)
	if len(listed.Items) != 0 {
		t.Fatal("删除后的结果数据集应从目录移除")
	}
	requireStatus(t, accountCall(routes, http.MethodGet, consoleDatasets+"/"+input+"/preview", other, "", ""), http.StatusOK)
	var remaining int64
	err := db.WithContext(ctx).Model(&entity.DatasetVersion{}).
		Where("workspace_id = ? AND dataset_id = ?", domain.WorkspaceID, finished.ResultID).Count(&remaining).Error
	if err != nil || remaining != 0 {
		t.Fatalf("删除登记应同时移除固定结果索引：%d，%v", remaining, err)
	}
	retained := workflowResponse[flowrun.View](t, call(routes, http.MethodGet, runs+"/"+accepted.ID, consoleToken, "", "", ""), http.StatusOK)
	if retained.Status != "COMPLETED" || retained.ResultID != "" || !retained.ResultDeleted {
		t.Fatal("已删除的结果应从原成功回执移除链接并标为已删除")
	}
	history := workflowResponse[struct{ Items []flowrun.View }](t, call(routes, http.MethodGet, runs, consoleToken, "", "", ""), http.StatusOK)
	if len(history.Items) != 2 || !history.Items[1].ResultDeleted || history.Items[1].ResultID != "" {
		t.Fatal("历史列表也应标记结果已删除")
	}
	for _, field := range []string{"dataset.delete_receipt", deleted.Header().Get(handler.RequestIDHeader), finished.ResultID} {
		if field == "" || !strings.Contains(deleteEvents.String(), field) {
			t.Fatal("删除日志缺少可关联的请求或结果编号")
		}
	}
	for _, secret := range []string{other, datasetRoot.Prefix, "delete-result"} {
		if strings.Contains(deleteEvents.String(), secret) {
			t.Fatal("删除日志不应输出会话、幂等键或存储路径")
		}
	}
	logText := events.String()
	for _, field := range []string{accepted.ID, queued.ID, finished.ResultID, "workflow.completed", "workflow.failed", failed.Code} {
		if !strings.Contains(logText, field) {
			t.Fatal("直连日志缺少已结算的运行编号、结果或失败原因")
		}
	}
	for _, secret := range []string{consoleToken, datasetRoot.Prefix, "fixture-sk"} {
		if strings.Contains(logText, secret) {
			t.Fatal("直连日志不应输出存储路径或凭证")
		}
	}
}
