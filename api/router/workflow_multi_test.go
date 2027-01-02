// 本文件通过真实路由和临时数据库验证两种汇合规则，录制和交付对象保存在内存中。
package router_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestWorkflowMerge 验证合并本身不产生任务，接管后按每条录制的两个父步骤调度。
func TestWorkflowMerge(t *testing.T) {
	db := newMemberTestDatabase(t)
	objects := newEpisodeStorage(t)
	routes, _ := workflowFixture(t, db, objects)
	first := workflowRecording(t, db, routes)
	flow := saveFixtureWorkflow(t, routes)
	right, down := flow.Graph.Nodes[0], flow.Graph.Nodes[0]
	right.ID = "right"
	down.ID = "down"
	flow.Graph.Nodes = append(flow.Graph.Nodes, right, graph.Node{ID: "join", Kind: graph.Join}, down)
	flow.Graph.Edges = []graph.Edge{
		{From: "input", To: "greet"},
		{From: "input", To: "right"},
		{From: "right", To: "join"},
		{From: "greet", To: "join"},
		{From: "join", To: "down"},
		{From: "down", To: "output"},
	}
	flow = updateCacheGraph(t, routes, flow)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	body := testDatasetJSON(t, flowrun.Request{Revision: flow.Revision, DatasetID: first, Parallelism: 2})
	queued := workflowResponse[flowrun.View](t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "merge", body), http.StatusAccepted)
	_, pool := workflowFixture(t, db, objects)
	result := finishCacheRun(t, t.Context(), routes, pool, path, queued.ID)
	if result.Status != "COMPLETED" || len(result.Steps) != 6 || result.ResultID == "" {
		t.Fatalf("合并结算异常 %s %s 步骤 %d", result.Status, result.Code, len(result.Steps))
	}
	assertWorkflowTaskCount(t, db, 6)
	preview := resultPreview(t, routes, result.ResultID)
	if len(preview.Samples) != 2 || len(preview.Samples[0].Annotations) != 3 || len(preview.Samples[1].Annotations) != 3 {
		t.Fatal("合并后录制或标注数量不符")
	}
}

// resultPreview 通过已登录成员读取发布副本的第一页。
func resultPreview(t *testing.T, routes http.Handler, id string) dataset.Preview {
	t.Helper()
	response := call(routes, http.MethodGet, consoleDatasets+"/"+id+"/preview", consoleToken, "", "", "")
	return workflowResponse[dataset.Preview](t, response, http.StatusOK)
}

// twoBatchStorage 使用不同目录和分段索引生成两批录制，共享一份合成视频。
func twoBatchStorage(t *testing.T) *deliveryBucket {
	t.Helper()
	objects := newVideoStorage(t)
	video := objects.bodies["raw/episodes/videos/cam/chunk-000/file-000.mp4"]
	second := singleCameraStorage(t, []int{10, 10, 20}, video)
	for key, body := range second.bodies {
		objects.bodies[strings.Replace(key, "raw/episodes/", "raw/second/", 1)] = body
	}
	return &deliveryBucket{
		datasetStorage: storageFromBodies(objects.bodies),
		root:           storage.Location{ConnectionID: "delivery", Bucket: "outputs", Prefix: "reviewed/"},
		files:          map[string][]byte{},
	}
}

// registerSecondBatch 登记第二批三条录制，沿用第一批授权的存储根。
func registerSecondBatch(t *testing.T, routes http.Handler) string {
	t.Helper()
	location := datasetRoot
	location.Prefix += "second/"
	registration := directoryCheckForm{Location: location}
	check := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", testDatasetJSON(t, registration))
	revision := workflowResponse[dataset.DirectoryCheck](t, check, http.StatusOK).Revision
	input := dataset.DirectoryImport{
		Name:     "第二批录制",
		Location: &location,
		Revision: revision,
	}
	response := call(routes, http.MethodPost, consoleDatasets, consoleToken, consoleOrigin, "second", testDatasetJSON(t, input))
	return workflowResponse[dataset.Dataset](t, response, http.StatusCreated).ID
}

// TestWorkflowMultiInput 两份输入从零编号，追加后逐条验证原始身份、视频、导出和再次使用。
func TestWorkflowMultiInput(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := twoBatchStorage(t)
	routes, pool := workflowFixture(t, db, bucket)
	first := workflowRecording(t, db, routes)
	extra := registerSecondBatch(t, routes)
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph.Nodes = append(flow.Graph.Nodes, graph.Node{ID: "extra", Kind: graph.InputNode}, graph.Node{ID: "both", Kind: graph.Append})
	flow.Graph.Edges = []graph.Edge{
		{From: "input", To: "both"},
		{From: "extra", To: "both"},
		{From: "both", To: "greet"},
		{From: "greet", To: "output"},
	}
	flow = updateCacheGraph(t, routes, flow)
	path := consoleWorkflows + "/" + flow.ID
	request := flowrun.Request{
		Revision:    flow.Revision,
		DatasetID:   first,
		Inputs:      map[string]string{"extra": first},
		Parallelism: 2,
	}
	// 每次读取保存的定义并重新检查全部来源。
	preflight := func() flowrun.Preflight {
		t.Helper()
		res := call(routes, http.MethodPost, path+"/preflight", consoleToken, consoleOrigin, "", testDatasetJSON(t, request))
		return workflowResponse[flowrun.Preflight](t, res, http.StatusOK)
	}
	if invalid := preflight(); invalid.Runnable || len(invalid.Issues) != 1 || invalid.Issues[0].NodeID != "both" {
		t.Fatal("未拦截重复录制")
	}
	request.Inputs = nil
	if missing := preflight(); missing.Runnable || len(missing.Issues) != 1 || missing.Issues[0].NodeID != "extra" {
		t.Fatal("缺少额外输入时应定位该输入卡")
	}
	request.Inputs = map[string]string{"extra": extra, "unused": first}
	unexpected := call(routes, http.MethodPost, path+"/preflight", consoleToken, consoleOrigin, "", testDatasetJSON(t, request))
	requireStatus(t, unexpected, http.StatusBadRequest)
	delete(request.Inputs, "unused")
	estimate := preflight()
	if !estimate.Runnable || estimate.Steps != 5 || estimate.Counts["extra"] != 3 || estimate.Counts["both"] != 5 {
		t.Fatalf("追加预检不符 %+v", estimate.Issues)
	}
	request.Basis = estimate.Basis
	runs := path + "/runs"
	queued := workflowResponse[flowrun.View](t, call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "multi", testDatasetJSON(t, request)), http.StatusAccepted)
	// 受理后重建执行服务，确保输入及依赖通过持久化恢复。
	_, pool = workflowFixture(t, db, bucket)
	result := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
	if result.Status != "COMPLETED" || result.Inputs["extra"] != extra || len(result.Steps) != 5 || result.ResultID == "" {
		t.Fatalf("追加结算异常 %s %s 步骤 %d", result.Status, result.Code, len(result.Steps))
	}
	if result.Layout == nil || result.Layout.Counts["input"] != 2 || result.Layout.Counts["extra"] != 3 || result.Layout.Counts["both"] != 5 {
		t.Fatal("多路回执丢失各路录制数")
	}
	other := workflowOtherMember(t, db)
	requireStatus(t, accountCall(routes, http.MethodGet, runs+"/"+queued.ID, other, "", ""), http.StatusNotFound)
	replay := workflowResponse[flowrun.View](t, call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "multi", testDatasetJSON(t, request)), http.StatusAccepted)
	if replay.ID != result.ID || replay.Inputs["extra"] != extra {
		t.Fatal("幂等重放未返回原运行和输入")
	}
	preview := resultPreview(t, routes, result.ResultID)
	if len(preview.Samples) != 5 {
		t.Fatal("追加后样本数不符")
	}
	for i, sample := range preview.Samples {
		expected := dataset.Origin{DatasetID: first, SourceKey: first, Episode: int64(i)}
		if i >= 2 {
			expected = dataset.Origin{DatasetID: extra, SourceKey: extra, Episode: int64(i - 2)}
		}
		if sample.Origin == nil || *sample.Origin != expected || sample.Episode.Index != int64(i) || len(sample.Annotations) != 1 {
			t.Fatalf("第 %d 条录制的来源、序号或标注有误", i)
		}
	}
	base := consoleDatasets + "/" + result.ResultID
	clip := call(routes, http.MethodGet, base+"/preview/video?episode=2&camera_key=cam&input_revision="+url.QueryEscape(preview.Samples[2].Revision), consoleToken, "", "", "")
	requireStatus(t, clip, http.StatusOK)
	playback := workflowResponse[dataset.VideoPlayback](t, clip, http.StatusOK)
	if !strings.HasPrefix(playback.URL, "https://media.test/raw/second/videos/cam/") || playback.From != 0 || playback.To != 1 {
		t.Fatal("追加录制应从第二批的首条原始时间窗播放")
	}
	export := call(routes, http.MethodPut, base+"/export", consoleToken, consoleOrigin, "", `{"connection_id":"delivery"}`)
	requireStatus(t, export, http.StatusOK)
	var manifest struct {
		Sources map[string]string `json:"sources"`
		Origins []dataset.Origin  `json:"origins"`
	}
	if err := json.Unmarshal(bucket.files["output/workflow/exports/"+result.ResultID+"/"+preview.ResultRevision+"/_SUCCESS.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Sources) != 2 || manifest.Sources[first] == manifest.Sources[extra] || len(manifest.Origins) != 5 || manifest.Origins[2] != *preview.Samples[2].Origin {
		t.Fatal("分来源导出清单错误")
	}
	review := dataset.Review{
		Name:    "校对追加结果",
		Changes: []dataset.Correction{{Episode: 2, ID: preview.Samples[2].Annotations[0].ID, Remove: true}},
	}
	saved := call(routes, http.MethodPost, base+"/reviews", consoleToken, consoleOrigin, "review-multi", testDatasetJSON(t, review))
	reviewed := workflowResponse[dataset.Dataset](t, saved, http.StatusCreated)
	corrected := resultPreview(t, routes, reviewed.ID)
	if len(corrected.Samples[2].Annotations) != 0 || *corrected.Samples[2].Origin != *preview.Samples[2].Origin {
		t.Fatal("校对副本丢失来源或未应用新标注")
	}
	// 原预检值不能用于换序后的定义。交换顺序后，源编号不随输出序号改变。
	edges := flow.Graph.Edges
	edges[0], edges[1] = edges[1], edges[0]
	flow = updateCacheGraph(t, routes, flow)
	request.Revision = flow.Revision
	stale := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "stale", testDatasetJSON(t, request))
	requireStatus(t, stale, http.StatusConflict)
	request.Basis = ""
	queued = workflowResponse[flowrun.View](t, call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "reorder", testDatasetJSON(t, request)), http.StatusAccepted)
	swapped := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
	reversed := resultPreview(t, routes, swapped.ResultID)
	if len(reversed.Samples) != 5 || *reversed.Samples[3].Origin != *preview.Samples[0].Origin || reversed.Samples[0].ID != preview.Samples[2].ID {
		t.Fatal("交换追加顺序改变了源身份")
	}
	flow.Graph = graph.Canvas{Edges: []graph.Edge{{From: "input", To: "output"}}}
	flow = updateCacheGraph(t, routes, flow)
	request = flowrun.Request{Revision: flow.Revision, DatasetID: result.ResultID}
	queued = workflowResponse[flowrun.View](t, call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "reuse", testDatasetJSON(t, request)), http.StatusAccepted)
	again := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
	if again.Status != "COMPLETED" || len(again.Steps) != 0 || again.ResultID == "" {
		t.Fatalf("再次引用失败 %s %s", again.Status, again.Code)
	}
	copy := resultPreview(t, routes, again.ResultID)
	if len(copy.Samples) != 5 || *copy.Samples[2].Origin != *preview.Samples[2].Origin {
		t.Fatal("再次发布丢失原始身份")
	}
	// 两份排列不同的已发布结果使用原始身份归集，每条保留两份不同的标注。
	flow.Graph = graph.Canvas{
		Nodes: []graph.Node{{ID: "extra", Kind: graph.InputNode}, {ID: "join", Kind: graph.Join}},
		Edges: []graph.Edge{{From: "input", To: "join"}, {From: "extra", To: "join"}, {From: "join", To: "output"}},
	}
	flow = updateCacheGraph(t, routes, flow)
	request = flowrun.Request{
		Revision:  flow.Revision,
		DatasetID: result.ResultID,
		Inputs:    map[string]string{"extra": swapped.ResultID},
	}
	queued = workflowResponse[flowrun.View](t, call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "combine", testDatasetJSON(t, request)), http.StatusAccepted)
	joined := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
	merged := resultPreview(t, routes, joined.ResultID)
	if len(merged.Samples) != 5 || merged.Samples[0].ID != preview.Samples[0].ID || len(merged.Samples[0].Annotations) != 2 {
		t.Fatal("重新汇合后未按原录制配对")
	}
	// 只允许第一批目录，第二批撤权后不能借第一批权限查看任何结果。
	firstRoot := datasetRoot
	firstRoot.Prefix += "episodes/"
	bucket.readRoot = &firstRoot
	requireStatus(t, call(routes, http.MethodGet, base+"/preview", consoleToken, "", "", ""), http.StatusForbidden)
	requireStatus(t, call(routes, http.MethodPut, base+"/export", consoleToken, consoleOrigin, "", `{"connection_id":"delivery"}`), http.StatusForbidden)
	bucket.readRoot = nil
	for i, object := range bucket.objects {
		if strings.Contains(object.Key, "/second/") && strings.HasSuffix(object.Key, ".mp4") {
			bucket.objects[i].PutTime++
		}
	}
	requireStatus(t, call(routes, http.MethodGet, base+"/preview", consoleToken, "", "", ""), http.StatusConflict)
}

// TestWorkflowMultiRollback 在发布登记和来源均写入后中断事务，再验证同名重试和删除范围。
func TestWorkflowMultiRollback(t *testing.T) {
	db := newMemberTestDatabase(t)
	database := store.NewDatabase(db)
	repo := store.NewDatasetRepository(database)
	ctx := t.Context()
	item := dataset.Dataset{ID: "result", Name: "校对副本", Source: dataset.SourceKodo}
	snapshot := dataset.ResultIndex{
		File:    entity.CloudFile{ObjectKey: "datasets/test/manifest.json", Size: 2, Digest: strings.Repeat("0", 64)},
		Sources: map[string]storage.Location{"one": datasetRoot, "two": datasetRoot},
	}
	interrupt := errors.New("模拟发布中断")
	err := database.Transaction(ctx, func(tx context.Context) error {
		if err := repo.InsertWorkflowResult(tx, domain.WorkspaceID, item, snapshot); err != nil {
			return err
		}
		return interrupt
	})
	if !errors.Is(err, interrupt) {
		t.Fatalf("未保留回滚原因 %v", err)
	}
	// 只检查本次工作台和结果下的来源，重试也必须重新插入登记及清单。
	countSources := func(want int64) {
		t.Helper()
		var count int64
		err := db.WithContext(ctx).Model(&entity.DatasetVersionSource{}).
			Where("workspace_id = ? AND dataset_id = ?", domain.WorkspaceID, item.ID).Count(&count).Error
		if err != nil || count != want {
			t.Fatalf("来源数 %d，期望 %d，错误 %v", count, want, err)
		}
	}
	countSources(0)
	if err := database.Transaction(ctx, func(tx context.Context) error {
		return repo.InsertWorkflowResult(tx, domain.WorkspaceID, item, snapshot)
	}); err != nil {
		t.Fatal(err)
	}
	countSources(2)
	if _, err := repo.Dataset(ctx, "another-workspace", item.ID); err == nil {
		t.Fatal("不应跨工作台读取来源")
	}
	if err := repo.DeleteDataset(ctx, domain.WorkspaceID, item.ID); err != nil {
		t.Fatal(err)
	}
	countSources(0)
}
