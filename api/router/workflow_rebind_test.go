// 本文件用换绑前后两个不同的录制验证结果来源映射。
package router_test

import (
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
)

// TestAppendReboundSource 对比换绑前后独立来源与再次追加后的预览状态。
func TestAppendReboundSource(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := twoBatchStorage(t)
	for key, body := range newEpisodeStorage(t).bodies {
		bucket.bodies[strings.Replace(key, "raw/episodes/", "raw/third/", 1)] = body
	}
	bucket.datasetStorage = storageFromBodies(bucket.bodies)
	routes, pool := workflowFixture(t, db, bucket)
	first := workflowRecording(t, db, routes)
	second := registerSecondBatch(t, routes)
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph = graph.Canvas{
		Nodes: []graph.Node{
			{ID: "extra", Kind: graph.InputNode},
			{ID: "both", Kind: graph.Append},
		},
		Edges: []graph.Edge{
			{From: "input", To: "both"},
			{From: "extra", To: "both"},
			{From: "both", To: "output"},
		},
	}
	flow = updateCacheGraph(t, routes, flow)
	runs := consoleWorkflows + "/" + flow.ID + "/runs"
	// 直接追加两路输入，避免引入外部算子服务。
	appendInputs := func(key, left, right string) string {
		t.Helper()
		req := flowrun.Request{
			Revision:  flow.Revision,
			DatasetID: left,
			Inputs:    map[string]string{"extra": right},
		}
		reply := call(routes, "POST", runs, consoleToken, consoleOrigin, key, testDatasetJSON(t, req))
		queued := workflowResponse[flowrun.View](t, reply, 202)
		finished := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
		if finished.Status != "COMPLETED" || finished.ResultID == "" {
			t.Fatal("无发布结果")
		}
		return finished.ResultID
	}
	original := appendInputs("original", first, second)
	previous := datasetRoot
	previous.Prefix += "episodes/"
	replacement := datasetRoot
	replacement.Prefix += "third/"
	body := testDatasetJSON(t, directoryCheckForm{Location: replacement})
	check := call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", body)
	revision := workflowResponse[dataset.DirectoryCheck](t, check, 200).Revision
	edit := dataset.Edit{
		Metadata: dataset.Metadata{Name: "第三批"},
		Directory: &dataset.DirectoryEdit{
			Previous: previous,
			DirectoryBinding: dataset.DirectoryBinding{
				Location: replacement,
				Revision: revision,
			},
		},
	}
	requireStatus(t, call(routes, "PATCH", consoleDatasets+"/"+first, consoleToken, consoleOrigin, "rebind", testDatasetJSON(t, edit)), 200)
	if len(resultPreview(t, routes, original).Samples) != 5 || len(resultPreview(t, routes, first).Samples) != 2 {
		t.Fatal("换绑改变了旧结果或新输入的样本范围")
	}
	for _, id := range []string{appendInputs("combined", original, first), appendInputs("swapped", first, original)} {
		page := resultPreview(t, routes, id)
		if len(page.Samples) != 7 {
			t.Fatal("旧目录与新目录必须同时可读")
		}
		origins := map[string]bool{}
		for _, sample := range page.Samples {
			if sample.Origin == nil {
				t.Fatal("追加后的样本缺少来源")
			}
			origins[sample.Origin.SourceKey] = true
		}
		if len(origins) != 3 {
			t.Fatal("同一登记的两个目录必须独立定位")
		}
		export := call(routes, "PUT", consoleDatasets+"/"+id+"/export", consoleToken, consoleOrigin, "", `{"connection_id":"delivery"}`)
		requireStatus(t, export, 200)
	}
}
