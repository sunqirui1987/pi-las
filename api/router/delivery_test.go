// 本文件通过控制台真实路由、临时 PostgreSQL 与视频替身验证结果复核和授权。
package router_test

import (
	"net/http"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/training"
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
	for _, sample := range before.Samples {
		if len(sample.Annotations) != 1 || sample.PrimaryAction != sample.Annotations[0].ID ||
			len(sample.Episode.ActionSegments) != 1 || sample.Episode.ActionSegments[0].Subtask != "夹住方块" {
			t.Fatal("动作工作流的子任务没有进入编辑器读取的主轨")
		}
	}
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
	text = `{"task_description":"人工复核","segments":[{"start":0,"end":2,"skill":"Pick","description":"抓取","subtask":"拿起红瓶"}]}`
	saved := save(http.StatusCreated)
	if saved == "" || saved == result.ResultID || save(http.StatusCreated) != saved {
		t.Fatal("校对副本幂等性错误")
	}
	after := read(saved)
	if len(after.Samples[0].Episode.ActionSegments) != 1 || after.Samples[0].Episode.ActionSegments[0].End != 2 || len(after.Samples[1].Annotations) != 0 || len(after.Samples[1].Episode.ActionSegments) != 0 {
		t.Fatal("校对未同步时间轴")
	}
	if after.Samples[0].Episode.ActionSegments[0].Subtask != "拿起红瓶" {
		t.Fatal("子任务未同步到校对后的时间线")
	}
	if read(result.ResultID).Samples[0].Episode.ActionSegments[0].End != 1 {
		t.Fatal("原始回执被修改")
	}
	// 同链接保存须更新工作流选中的标注，不能新建一条互相遮挡的人工轨道。
	edit.Name = ""
	edit.Base = &before.ResultRevision
	edit.Changes = edit.Changes[:1]
	edit.Changes[0].Revision = before.Samples[0].Revision
	response := call(routes, http.MethodPost, endpoint, consoleToken, consoleOrigin, "review-current", testDatasetJSON(t, edit))
	if workflowResponse[dataset.Dataset](t, response, http.StatusCreated).ID != result.ResultID {
		t.Fatal("修改工作流结果后链接发生变化")
	}
	current := read(result.ResultID)
	updated := current.Samples[0]
	if current.ResultRevision == before.ResultRevision || updated.PrimaryAction != before.Samples[0].PrimaryAction ||
		len(updated.Annotations) != 1 || updated.Annotations[0].Text != text ||
		len(updated.Episode.ActionSegments) != 1 || updated.Episode.ActionSegments[0].Subtask != "拿起红瓶" {
		t.Fatal("同链接保存后工作流标注与编辑器时间轴不一致")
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

// TestCloudReviewReload 验证云端失败不能登记假成功，重试和重建网关均从同一个不可变对象恢复主轨。
func TestCloudReviewReload(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := newManagedBucket(newEpisodeStorage(t))
	routes, _ := workflowFixture(t, db, bucket)
	id := workflowRecording(t, db, routes)
	sample := resultPreview(t, routes, id).Samples[0]
	text := `{"task_description":"整理","segments":[{"start":0,"end":0.01,"skill":"接触","description":"触碰","subtask":"碰到盒子"}]}`
	change := dataset.Correction{
		Episode:  sample.Episode.Index,
		Revision: sample.Revision,
		ID:       "manual/actions",
		Text:     &text,
	}
	// save 以同一份请求重试，成功后应始终返回最初的登记。
	save := func(status int) string {
		t.Helper()
		body := testDatasetJSON(t, dataset.Review{Name: "云端校对", Changes: []dataset.Correction{change}})
		response := call(routes, http.MethodPost, consoleDatasets+"/"+id+"/reviews", consoleToken, consoleOrigin, "cloud-edit", body)
		return workflowResponse[dataset.Dataset](t, response, status).ID
	}
	bucket.interrupt = true
	save(http.StatusConflict)
	if len(bucket.files) != 0 {
		t.Fatal("写入失败产生了结果对象")
	}
	bucket.interrupt = false
	saved := save(http.StatusCreated)
	routes, _ = workflowFixture(t, db, bucket)
	if saved == "" || saved == id || saved != save(http.StatusCreated) || len(bucket.files) != 1 {
		t.Fatal("重试没有复用已登记的云端版本")
	}
	after := resultPreview(t, routes, saved).Samples[0]
	if after.PrimaryAction != change.ID || len(after.Episode.ActionSegments) != 1 || after.Episode.ActionSegments[0].Subtask != "碰到盒子" || after.Revision != sample.Revision {
		t.Fatal("刷新后没有恢复原修订上的子任务")
	}
	// preflight 必须使用与播放器相同的云端主轨，不能在新对象损坏时悄悄退回总任务。
	preflight := func(status int) training.Plan {
		t.Helper()
		req := training.Request{IDs: []string{saved}, Template: "python", Horizon: 1}
		response := call(routes, http.MethodPost, "/internal/training/preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, req))
		return workflowResponse[training.Plan](t, response, status)
	}
	if preflight(http.StatusOK).Quality.SubtaskFrames != 1 {
		t.Fatal("校对版首帧未带入训练预检")
	}
	for key, original := range bucket.files {
		bucket.files[key] = make([]byte, len(original))
		requireStatus(t, call(routes, http.MethodGet, consoleDatasets+"/"+saved+"/preview", consoleToken, "", "", ""), http.StatusConflict)
		preflight(http.StatusConflict)
		bucket.files[key] = original
	}
	oldRoot := bucket.root
	bucket.root.Prefix = "different/"
	requireStatus(t, call(routes, http.MethodGet, consoleDatasets+"/"+saved+"/preview", consoleToken, "", "", ""), http.StatusForbidden)
	preflight(http.StatusForbidden)
	bucket.root = oldRoot
	// 在校对版上继续编辑，不应把已发布的旧版本或上游录制一起修改。
	text = `{"task_description":"整理","segments":[{"start":0,"end":0.01,"skill":"接触","description":"触碰","subtask":"轻触盒子"}]}`
	next := dataset.Review{Name: "继续校对", Changes: []dataset.Correction{change}}
	response := call(routes, http.MethodPost, consoleDatasets+"/"+saved+"/reviews", consoleToken, consoleOrigin, "next-edit", testDatasetJSON(t, next))
	again := workflowResponse[dataset.Dataset](t, response, http.StatusCreated)
	if again.ID == saved || len(bucket.files) != 2 || resultPreview(t, routes, again.ID).Samples[0].Episode.ActionSegments[0].Subtask != "轻触盒子" {
		t.Fatal("连续校对没有写入新的主轨")
	}
	if resultPreview(t, routes, saved).Samples[0].Episode.ActionSegments[0].Subtask != "碰到盒子" {
		t.Fatal("旧版子任务被覆盖")
	}
	if resultPreview(t, routes, id).Samples[0].PrimaryAction != sample.PrimaryAction {
		t.Fatal("原始录制被覆盖")
	}
}
