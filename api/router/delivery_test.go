// 本文件通过控制台真实路由、临时 PostgreSQL 与视频替身验证结果复核和授权。
package router_test

import (
	"net/http"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// TestReviewDelivery 校对不能覆盖原结果，错误时间段不能发布，输入授权不能用作结果授权。
func TestReviewDelivery(t *testing.T) {
	model := &workflowVideoModel{t: t}
	routes, pool, id := mockVideoWorkflow(t, model)
	change := workflow.Change{
		Name: "结果复核",
		Graph: graph.Canvas{
			Nodes: []graph.Node{{ID: "actions", Ref: worknode.Ref{ID: "system:" + actionTask, Version: 2}}},
			Edges: []graph.Edge{{From: "input", To: "actions"}, {From: "actions", To: "output"}},
		},
	}
	flow := workflowResponse[workflow.Detail](t, call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change)), http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: id, Parallelism: 2}
	accepted := workflowResponse[flowrun.View](t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "review-input", testDatasetJSON(t, input)), http.StatusAccepted)
	result := finishCacheRun(t, t.Context(), routes, pool, path, accepted.ID)
	if result.Status != "COMPLETED" || len(result.Steps) != 2 || model.clips != 2 {
		t.Fatalf("批次执行失败 %s", result.Code)
	}
	// read 用新请求检查发布后的不可变快照。
	read := func(id string) dataset.Preview {
		t.Helper()
		return workflowResponse[dataset.Preview](t, call(routes, http.MethodGet, consoleDatasets+"/"+id+"/preview", consoleToken, "", "", ""), http.StatusOK)
	}
	before := read(result.ResultID)
	base := consoleDatasets + "/" + result.ResultID
	endpoint := base + "/reviews"
	text := `{"task_description":"人工复核","segments":[{"start":0,"end":12,"skill":"Pick","description":"抓取"}]}`
	edit := dataset.Review{Name: "手工调整", Changes: []dataset.Correction{
		{Episode: 0, ID: before.Samples[0].Annotations[0].ID, Text: &text},
		{Episode: 1, ID: before.Samples[1].Annotations[0].ID, Remove: true},
	}}
	// save 验证失败后可修正，重放则必须返回同一副本。
	save := func(code int) string {
		t.Helper()
		response := call(routes, http.MethodPost, endpoint, consoleToken, consoleOrigin, "review-change", testDatasetJSON(t, edit))
		return workflowResponse[struct {
			ID string `json:"dataset_id"`
		}](t, response, code).ID
	}
	save(http.StatusBadRequest)
	text = `{"task_description":"人工复核","segments":[{"start":0,"end":2,"skill":"Pick","description":"抓取"}]}`
	saved := save(http.StatusCreated)
	if saved == "" || saved == result.ResultID || save(http.StatusCreated) != saved {
		t.Fatal("校对副本幂等性错误")
	}
	after := read(saved)
	if len(after.Samples[0].Episode.ActionSegments) != 1 || after.Samples[0].Episode.ActionSegments[0].End != 2 || len(after.Samples[1].Annotations) != 0 || len(after.Samples[1].Episode.ActionSegments) != 0 {
		t.Fatal("校对未同步时间轴")
	}
	if read(result.ResultID).Samples[0].Episode.ActionSegments[0].End != 1 {
		t.Fatal("原始回执被修改")
	}
	quality := workflowResponse[dataset.Quality](t, call(routes, http.MethodGet, consoleDatasets+"/"+saved+"/quality", consoleToken, "", "", ""), http.StatusOK)
	if quality.Annotated != 1 || len(quality.Inspect) != 1 || quality.Inspect[0] != 1 {
		t.Fatal("空结果定位错误")
	}
	if got := call(routes, http.MethodPut, base+"/export", consoleToken, consoleOrigin, "", `{"connection_id":"input"}`); got.Code != http.StatusForbidden {
		t.Fatalf("错误结果根应拒绝，实际 %d", got.Code)
	}
	if got := call(routes, http.MethodPut, base+"/export", consoleToken, "https://other.invalid", "", `{"connection_id":"input"}`); got.Code != http.StatusForbidden {
		t.Fatal("跨原点导出未拒绝")
	}
}
