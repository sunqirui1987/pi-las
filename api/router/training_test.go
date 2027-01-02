// 本文件用真实成员会话、独立 PostgreSQL schema 和显式内存存储验证训练接入。
package router_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/training"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestTrainingPlan 覆盖预检、并发重放、重新装配、范围下载、撤权和跨成员拒绝。
func TestTrainingPlan(t *testing.T) {
	db := newMemberTestDatabase(t)
	storage := newEpisodeStorage(t)
	// 对象正文使用内存夹具，录制目录走和真实网关相同的凭证与成员授权查询。
	grants, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	storage.grants = grants
	routes := assembleTestRoutes(t, db, storage)
	id := workflowRecording(t, db, routes)
	const base = "/internal/training/"
	request := training.Request{IDs: []string{id}, Template: "python", Horizon: 1, Validation: 25}
	form := testDatasetJSON(t, request)
	requireStatus(t, call(routes, "POST", base+"preview", publicToken, consoleOrigin, "", form), 401)
	requireStatus(t, call(routes, "POST", base+"preview", consoleToken, "https://other.example.test", "", form), 403)
	preview := workflowResponse[training.Plan](t, call(routes, "POST", base+"preview", consoleToken, consoleOrigin, "", form), 200)
	if len(preview.Sources) != 1 || len(preview.Sources[0].Validation) != 1 || len(preview.Sources[0].Profile.Action) != 1 {
		t.Fatal("预检特征或划分有误")
	}
	// 该夹具未声明机型，机位名为 cam，且图像通道在前，允许通用读取但不能误报为可直接导出。
	if len(preview.Issues) != 0 || !slices.Equal(preview.Sources[0].ExportIssues, []string{"未声明机型", "机位字段须为 observation.images.<机位名>", "缺少有效的 RGB 机位尺寸"}) {
		t.Fatal("标准目录诊断与通用读取条件未分开")
	}
	unsupported := request
	unsupported.Template = "lingbot"
	check := call(routes, "POST", base+"preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, unsupported))
	blocked := workflowResponse[training.Plan](t, check, 200)
	if len(blocked.Issues) == 0 {
		t.Fatal("灵波模板误接纳了单轴数据")
	}
	unsupported.Revision = blocked.Revision
	requireStatus(t, call(routes, "POST", base+"plans", consoleToken, consoleOrigin, "blocked", testDatasetJSON(t, unsupported)), 400)
	request.Revision = "changed"
	requireStatus(t, call(routes, "POST", base+"plans", consoleToken, consoleOrigin, "plan", testDatasetJSON(t, request)), 409)
	request.Revision = preview.Revision
	form = testDatasetJSON(t, request)
	responses := parallelCalls(3, func(_ int) *httptest.ResponseRecorder {
		return call(routes, "POST", base+"plans", consoleToken, consoleOrigin, "plan", form)
	})
	plan := workflowResponse[training.Plan](t, responses[0], 201)
	for _, response := range responses {
		if workflowResponse[training.Plan](t, response, 201).ID != plan.ID {
			t.Fatal("重复建立了接入计划")
		}
	}
	request.Horizon = 2
	requireStatus(t, call(routes, "POST", base+"plans", consoleToken, consoleOrigin, "plan", testDatasetJSON(t, request)), 409)
	routes = assembleTestRoutes(t, db, storage)
	if len(workflowResponse[[]training.Plan](t, call(routes, "GET", base+"plans", consoleToken, "", "", ""), 200)) != 1 {
		t.Fatal("计划未持久化")
	}
	target := base + "plans/" + plan.ID
	stream := "/v1/training/" + plan.ID + "/"
	token := publicToken
	grant := func(key string) {
		t.Helper()
		body := `{"api_key_id":"client"}`
		response := call(routes, "POST", target+"/key", consoleToken, consoleOrigin, key, body)
		requireStatus(t, response, 200)
		if strings.Contains(response.Body.String(), token) {
			t.Fatal("回执泄漏了训练授权")
		}
	}
	read := func(name string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", stream+name, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		return rec
	}
	requireStatus(t, read("manifest"), 404)
	requireStatus(t, call(routes, "POST", target+"/key", consoleToken, consoleOrigin, "wrong", `{"api_key_id":"other"}`), 400)
	grant("issue")
	grant("issue")
	requireStatus(t, call(routes, "POST", target+"/key", consoleToken, consoleOrigin, "issue", `{"api_key_id":""}`), 409)
	routes = assembleTestRoutes(t, db, storage)
	requireStatus(t, call(routes, "GET", stream+"manifest", consoleToken, "", "", ""), 401)
	manifest := workflowResponse[training.Plan](t, read("manifest"), 200)
	if !slices.Equal(manifest.Sources[0].ExportIssues, preview.Sources[0].ExportIssues) {
		t.Fatal("训练机收到的导出诊断与预检不一致")
	}
	requireStatus(t, read("set-02/index"), 404)
	requireStatus(t, read("set-01/unknown"), 404)
	index := read("set-01/index")
	if strings.Contains(index.Body.String(), "raw/episodes") {
		t.Fatal("索引泄漏了云端位置")
	}
	episodes := workflowResponse[dataset.TrainingIndex](t, index, 200).Episodes
	part := "set-01/" + episodes[0].Data
	response := read(part)
	requireStatus(t, response, 200)
	etag := response.Header().Get("ETag")
	if etag == "" || response.Header().Get("X-Content-SHA256") != auth.TokenDigest(response.Body.String()) {
		t.Fatal("分片缺少内容校验")
	}
	req := httptest.NewRequest("GET", stream+part, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Range", "bytes=12-39")
	req.Header.Set("If-Range", etag)
	partial := httptest.NewRecorder()
	routes.ServeHTTP(partial, req)
	requireStatus(t, partial, 206)
	if !bytes.Equal(partial.Body.Bytes(), response.Body.Bytes()[12:40]) {
		t.Fatal("续传内容不一致")
	}
	beta := strings.Repeat("b", 64)
	update := db.WithContext(t.Context()).Model(&entity.User{}).Where("id = ?", "beta").Updates(struct {
		AuthKey       string
		AuthExpiresAt time.Time
	}{digest(beta), time.Now().Add(time.Hour)})
	if update.Error != nil || update.RowsAffected != 1 {
		t.Fatal("未能设置测试成员会话")
	}
	// 另一名成员只能管理自己的授权和记录。
	for _, method := range []string{"GET", "DELETE", "POST"} {
		endpoint := target
		if method == "POST" {
			endpoint += "/key"
		}
		req := httptest.NewRequest(method, endpoint, strings.NewReader(`{"api_key_id":"client"}`))
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: beta})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", consoleOrigin)
		req.Header.Set("Idempotency-Key", "foreign")
		denied := httptest.NewRecorder()
		routes.ServeHTTP(denied, req)
		requireStatus(t, denied, 404)
	}
	setRecordingDisabled := func(disabled bool) {
		t.Helper()
		result := db.WithContext(t.Context()).Model(&entity.KodoConnection{}).
			Where("workspace_id = ? AND id = ?", domain.WorkspaceID, datasetRoot.ConnectionID).
			Update("disabled", disabled)
		if result.Error != nil || result.RowsAffected != 1 {
			t.Fatal("未能切换测试目录授权")
		}
	}
	setRecordingDisabled(true)
	requireStatus(t, read(part), 403)
	requireStatus(t, read("set-01/index"), 403)
	setRecordingDisabled(false)
	requireStatus(t, read(part), 200)
	// 禁用发布人后，已有缓存和仍有效的服务凭证都不能继续取数。
	setPublisherDisabled := func(disabled bool) {
		t.Helper()
		result := db.WithContext(t.Context()).Model(&entity.User{}).
			Where("id = ?", "alpha").Update("disabled", disabled)
		if result.Error != nil || result.RowsAffected != 1 {
			t.Fatal("未能切换发布人状态")
		}
	}
	setPublisherDisabled(true)
	requireStatus(t, read(part), 403)
	requireStatus(t, read("manifest"), 403)
	setPublisherDisabled(false)
	requireStatus(t, read("set-01/index"), 200)
	for i := range storage.objects {
		storage.objects[i].PutTime++
	}
	requireStatus(t, read("set-01/index"), 409)
	extra := publicToken + "-second"
	row := entity.ClientToken{ID: "second", WorkspaceID: "workspace", Name: "第二台", Digest: digest(extra)}
	if err := db.WithContext(t.Context()).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(routes, "GET", stream+"manifest", extra, "", "", ""), 404)
	requireStatus(t, call(routes, "POST", target+"/key", consoleToken, consoleOrigin, "rotate", `{"api_key_id":"second"}`), 200)
	requireStatus(t, read("manifest"), 404)
	token = extra
	requireStatus(t, read("manifest"), 200)
	if err := db.WithContext(t.Context()).Where("workspace_id = ? AND id = ?", row.WorkspaceID, row.ID).Delete(&entity.ClientToken{}).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, read("manifest"), 401)
	token = publicToken
	grant("again")
	requireStatus(t, call(routes, "POST", target+"/key", consoleToken, consoleOrigin, "unlink", `{"api_key_id":""}`), 200)
	requireStatus(t, read("manifest"), 404)
	grant("final")
	for range 2 {
		requireStatus(t, call(routes, "DELETE", target, consoleToken, consoleOrigin, "remove", ""), 200)
	}
	requireStatus(t, read("manifest"), 404)
	requireStatus(t, call(routes, "GET", target, consoleToken, "", "", ""), 404)
	requireStatus(t, call(routes, "GET", consoleDatasets+"/"+id, consoleToken, "", "", ""), 200)
}

// TestTrainingDuplicates 用真实工作流追加两个原始登记，验证重叠统计和绕过预检的写入拒绝。
func TestTrainingDuplicates(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, pool := workflowFixture(t, db, twoBatchStorage(t))
	first := workflowRecording(t, db, routes)
	second := registerSecondBatch(t, routes)
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph.Nodes = append(flow.Graph.Nodes,
		graph.Node{ID: "extra", Kind: graph.InputNode},
		graph.Node{ID: "both", Kind: graph.Append},
	)
	flow.Graph.Edges = []graph.Edge{
		{From: "input", To: "both"},
		{From: "extra", To: "both"},
		{From: "both", To: "greet"},
		{From: "greet", To: "output"},
	}
	flow = updateCacheGraph(t, routes, flow)
	path := consoleWorkflows + "/" + flow.ID
	job := flowrun.Request{
		Revision:    flow.Revision,
		DatasetID:   first,
		Inputs:      map[string]string{"extra": second},
		Parallelism: 2,
	}
	check := call(routes, "POST", path+"/preflight", consoleToken, consoleOrigin, "", testDatasetJSON(t, job))
	job.Basis = workflowResponse[flowrun.Preflight](t, check, 200).Basis
	runs := path + "/runs"
	run := call(routes, "POST", runs, consoleToken, consoleOrigin, "append", testDatasetJSON(t, job))
	queued := workflowResponse[flowrun.View](t, run, 202)
	result := finishCacheRun(t, t.Context(), routes, pool, runs, queued.ID)
	request := training.Request{
		IDs:      []string{first, second, result.ResultID},
		Template: "python",
		Horizon:  1,
	}
	preview := call(routes, "POST", "/internal/training/preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, request))
	plan := workflowResponse[training.Plan](t, preview, 200)
	if len(plan.Overlaps) != 2 || plan.Overlaps[0].Count != 2 || plan.Overlaps[1].Count != 3 ||
		!slices.Equal(plan.Overlaps[0].Aliases, []string{"set-01", "set-03"}) || !plan.Sources[2].IsResult {
		t.Fatal("未准确识别两份原始录制和追加结果的重叠")
	}
	request.Revision = plan.Revision
	blocked := call(routes, "POST", "/internal/training/plans", consoleToken, consoleOrigin, "duplicate", testDatasetJSON(t, request))
	requireStatus(t, blocked, 400)
	if plan.Quality.Removed != 5 || plan.Quality.Total != 5 || plan.Quality.Annotated != 5 || len(plan.Sources[2].Train) != 0 {
		t.Fatal("重复副本、标注覆盖或训练集数量不符")
	}
	request.Merge = true
	published := call(routes, "POST", "/internal/training/plans", consoleToken, consoleOrigin, "merged", testDatasetJSON(t, request))
	fixed := workflowResponse[training.Plan](t, published, 201)
	token := publicToken
	grant := call(routes, "POST", "/internal/training/plans/"+fixed.ID+"/key", consoleToken, consoleOrigin, "grant", `{"api_key_id":"client"}`)
	requireStatus(t, grant, 200)
	response := call(routes, "GET", "/v1/training/"+fixed.ID+"/set-01/index", token, "", "", "")
	index := workflowResponse[dataset.TrainingIndex](t, response, 200)
	if len(index.Episodes[0].Supplements) != 1 || len(index.Episodes[0].Supplements[0].Sample.Annotations) != 1 {
		t.Fatal("合并丢失追加结果的标注")
	}
	request.IDs = []string{result.ResultID}
	rechecked := call(routes, "POST", "/internal/training/preview", consoleToken, consoleOrigin, "", testDatasetJSON(t, request))
	resolved := workflowResponse[training.Plan](t, rechecked, 200)
	if len(resolved.Overlaps) != 0 || len(resolved.Sources[0].Lengths) != 5 {
		t.Fatal("保留追加结果后丢失了独有示范")
	}
}
