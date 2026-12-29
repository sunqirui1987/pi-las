// 本文件通过真实路由和 PostgreSQL 验证数据集直连，不调用算子或外部模型。
package router_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// TestWorkflowDatasetPassthrough 验证空图可保存但拒绝运行、直连受理、原回执重放和固定修订输出。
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
	incomplete := testDatasetJSON(t, workflow.RunRequest{Revision: flow.Revision, DatasetID: input})
	requireStatus(t, call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "incomplete", incomplete), http.StatusUnprocessableEntity)

	change.Revision = flow.Revision
	change.Graph.Edges = []workflow.Edge{{From: workflow.InputNode, To: workflow.OutputNode}}
	saved := call(routes, http.MethodPut, path, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow = workflowResponse[workflow.Detail](t, saved, http.StatusOK)
	body := testDatasetJSON(t, workflow.RunRequest{Revision: flow.Revision, DatasetID: input})
	response := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "passthrough", body)
	accepted := workflowResponse[workflow.RunView](t, response, http.StatusAccepted)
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
	finished := workflowResponse[workflow.RunView](t, result, http.StatusOK)
	if finished.Status != "COMPLETED" || finished.ResultID == "" || finished.ResultID == input || len(finished.Steps) != 0 {
		t.Fatalf("直连结算应生成独立结果且没有子步骤，实际 %s/%s", finished.Status, finished.Code)
	}
	previewURL := consoleDatasets + "/" + finished.ResultID + "/preview"
	preview := workflowResponse[dataset.Preview](t, accountCall(routes, http.MethodGet, previewURL, other, "", ""), http.StatusOK)
	if len(preview.Samples) != 2 {
		t.Fatal("共享直连结果没有保留全部 Episode")
	}

	second := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "changed-source", body)
	queued := workflowResponse[workflow.RunView](t, second, http.StatusAccepted)
	for i, object := range objects.objects {
		if strings.HasSuffix(object.Key, "meta/info.json") {
			objects.objects[i].PutTime++
		}
	}
	runQueuedStep(t, ctx, restarted)
	result = call(routes, http.MethodGet, runs+"/"+queued.ID, consoleToken, "", "", "")
	failed := workflowResponse[workflow.RunView](t, result, http.StatusOK)
	if failed.Status != "FAILED" || failed.Code != "INPUT_REVISION_CHANGED" || failed.ResultID != "" {
		t.Fatalf("输入修订变化时不能发布结果，实际 %s/%s", failed.Status, failed.Code)
	}
	logText := events.String()
	for _, field := range []string{accepted.ID, queued.ID, finished.ResultID, "workflow.claimed", "workflow.completed", "workflow.failed", failed.Code} {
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
