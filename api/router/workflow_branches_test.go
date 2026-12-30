// 本文件从真实控制台入口验证工作流分支、预览与结果发布，录制与算子使用本地夹具。
package router_test

import (
	"net/http"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
)

// TestWorkflowBranches 验证两条分支在接管后按同一条录制合并，预览不产生额外任务。
func TestWorkflowBranches(t *testing.T) {
	db := newMemberTestDatabase(t)
	objects := newEpisodeStorage(t)
	routes, _ := workflowFixture(t, db, objects)
	flow := saveFixtureWorkflow(t, routes)
	input := workflowRecording(t, db, routes)
	g := &flow.Graph
	g.Preview = &graph.PreviewPosition{X: 900, Y: 150}
	second := g.Nodes[0]
	second.ID = "another"
	g.Nodes = append(g.Nodes, second)
	g.Edges = append(g.Edges,
		graph.Edge{From: "input", To: "another"},
		graph.Edge{From: "another", To: "output"},
		graph.Edge{From: "output", To: "preview"},
	)
	flow = updateCacheGraph(t, routes, flow)
	if flow.Graph.Preview == nil || flow.Graph.Preview.X != 900 {
		t.Fatal("预览位置未保存")
	}
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	body := testDatasetJSON(t, flowrun.Request{Revision: flow.Revision, DatasetID: input, Parallelism: 2})
	queued := workflowResponse[flowrun.View](t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "fork", body), http.StatusAccepted)
	_, pool := workflowFixture(t, db, objects)
	result := finishCacheRun(t, t.Context(), routes, pool, path, queued.ID)
	if result.Status != "COMPLETED" || len(result.Steps) != 4 || result.ResultID == "" {
		t.Fatalf("分支结算不符 %s %s 步骤 %d", result.Status, result.Code, len(result.Steps))
	}
	assertWorkflowTaskCount(t, db, 4)
	response := call(routes, http.MethodGet, consoleDatasets+"/"+result.ResultID+"/preview", consoleToken, "", "", "")
	preview := workflowResponse[dataset.Preview](t, response, http.StatusOK)
	if len(preview.Samples) != 2 {
		t.Fatal("输出丢失录制")
	}
	for _, sample := range preview.Samples {
		if len(sample.Annotations) != 2 {
			t.Fatal("同条录制缺少分支结果")
		}
	}
	other := workflowOtherMember(t, db)
	requireStatus(t, accountCall(routes, http.MethodGet, path+"/"+queued.ID, other, "", ""), http.StatusNotFound)
}
