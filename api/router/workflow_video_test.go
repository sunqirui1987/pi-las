// 本文件使用真实 PostgreSQL 和两段录制验证直接入队、逐条执行和发布，模型为 HTTP 替身。
package router_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestWorkflowVideoRun 验证成员提交后直接逐条执行，超时、连接变化和未知派发不发布。
func TestWorkflowVideoRun(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	objects := newVideoStorage(t)
	var events bytes.Buffer
	logger := logging.New(&events)
	ctx := logging.WithLogger(t.Context(), logger)
	model := &workflowVideoModel{t: t}
	client := &http.Client{Transport: annotationTransport(model.respond)}
	rawRoutes, pool := assembleRoutesWithWorkflows(t, db, objects, client, annotationResolver{}, 1)
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawRoutes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	database := store.NewDatabase(db)
	connections, err := store.NewModelConnectionRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	// 画布列举和详情均按发布契约判断，不需要管理员先发送演示视频。
	list := call(routes, http.MethodGet, "/internal/work-nodes", consoleToken, "", "", "")
	nodes := workflowResponse[struct{ Items []worknode.Summary }](t, list, http.StatusOK).Items
	if len(nodes) < 5 {
		t.Fatalf("应列出单步和组合工作节点，实际 %d", len(nodes))
	}
	for _, node := range nodes {
		if !node.Ready || node.BlockedBy != "" {
			t.Fatalf("已发布节点 %s 不应等待独立测试", node.ID)
		}
	}
	detail := call(routes, http.MethodGet, "/internal/work-nodes/system:"+actionTask, consoleToken, "", "", "")
	if node := workflowResponse[worknode.Detail](t, detail, http.StatusOK); !node.Ready || node.BlockedBy != "" {
		t.Fatal("动作时序标注应可在工作节点内执行")
	}
	change := workflow.Change{
		Name: "逐条动作标注",
		Graph: graph.Canvas{
			Nodes: []graph.Node{{ID: "annotate", Ref: worknode.Ref{ID: "system:" + actionTask, Version: 2}}},
			Edges: []graph.Edge{{From: "input", To: "annotate"}, {From: "annotate", To: "output"}},
		},
	}
	flow := workflowResponse[workflow.Detail](t, call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change)), http.StatusCreated)
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	other := workflowOtherMember(t, db)
	path := consoleWorkflows + "/" + flow.ID
	body := testDatasetJSON(t, input)
	// 缺少真实依赖时拒绝本次运行，仍保留节点定位和排障原因。
	missing := call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "missing-model", body)
	problem := workflowResponse[domain.Error](t, missing, http.StatusForbidden)
	if problem.NodeID != "annotate" || problem.Code != "NO_ALLOWED_ROUTE" || !strings.Contains(problem.Message, "未配置模型连接") {
		t.Fatal("模型连接缺失应定位到当前工作节点")
	}
	requireIdleQueue(t, ctx, pool)
	_, err = connections.Save(ctx, domain.WorkspaceID, modelconnection.Update{
		BaseURL: "https://model.example.test/v1", APIKey: fixtureModelKey, DefaultModel: "fixture-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	// submit 使用成员会话和显式幂等键受理一次运行。
	submit := func(key string) flowrun.View {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, path+"/runs", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", consoleOrigin)
		request.Header.Set("Idempotency-Key", key)
		request.Header.Set("Authorization", "Bearer "+other)
		response := httptest.NewRecorder()
		routes.ServeHTTP(response, request)
		run := workflowResponse[flowrun.View](t, response, http.StatusAccepted)
		if run.Status != "PENDING" || run.Code != "" {
			t.Fatal("视频运行应与普通步骤一样直接排队")
		}
		return run
	}
	// read 使用原发起人的会话读取运行结果。
	read := func(id string) flowrun.View {
		t.Helper()
		return workflowResponse[flowrun.View](t, accountCall(routes, http.MethodGet, path+"/runs/"+id, other, "", ""), http.StatusOK)
	}
	queued := submit("direct")
	if submit("direct").ID != queued.ID || model.clips != 0 {
		t.Fatal("同键重试应返回原回执，模型只能由后台调用")
	}
	requireStatus(t, call(routes, http.MethodGet, path+"/runs/"+queued.ID, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, path+"/approvals", consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodPost, path+"/approvals/"+queued.ID, consoleToken, consoleOrigin, "", "{}"), http.StatusNotFound)

	// 首条执行后重建执行池，读取原检查点后再完成剩余步骤。
	runQueuedStep(t, ctx, pool)
	runQueuedStep(t, ctx, pool)
	_, restarted := assembleRoutesWithWorkflows(t, db, objects, client, annotationResolver{}, 1)
	if model.clips != 1 || read(queued.ID).ResultID != "" {
		t.Fatal("首条完成时不得发布部分数据集")
	}
	for range 5 {
		runQueuedStep(t, ctx, restarted)
	}
	finished := read(queued.ID)
	if finished.Status != "COMPLETED" || finished.ResultID == "" || model.clips != 2 {
		t.Fatalf("两条 Episode 应各执行一次并发布，实际 %s/%s，片段数 %d", finished.Status, finished.Code, model.clips)
	}
	previewURL := consoleDatasets + "/" + finished.ResultID + "/preview"
	preview := workflowResponse[dataset.Preview](t, accountCall(routes, http.MethodGet, previewURL, other, "", ""), http.StatusOK)
	if len(preview.Samples) != 2 {
		t.Fatal("结果应保留两条录制")
	}
	sourceURL := consoleDatasets + "/" + input.DatasetID + "/preview"
	source := workflowResponse[dataset.Preview](t, accountCall(routes, http.MethodGet, sourceURL, other, "", ""), http.StatusOK)
	for index, sample := range preview.Samples {
		segments := sample.Episode.ActionSegments
		if len(segments) != 1 || segments[0].Skill != "Pick" || segments[0].Subtask != "夹住方块" || segments[0].Start != 0 || segments[0].End != 1 {
			t.Fatal("动作摘要未写入对应的结果时间轴")
		}
		if len(source.Samples[index].Annotations) != 0 || sample.Revision != source.Samples[index].Revision {
			t.Fatal("发布动作结果不应改变原录制或向输入追加标注")
		}
		if len(sample.Annotations) != 1 || sample.Annotations[0].Field != actionTask || sample.Annotations[0].OperatorID != actionTask || !strings.Contains(sample.Annotations[0].Text, fmt.Sprintf("fixture-episode-%d", index)) {
			t.Fatal("模型结果未回填到对应的 Episode")
		}
	}

	// 画布的两种局部运行也直接调用算子，只返回本人的逐条结果。
	for _, mode := range []string{graph.ModeNode, graph.ModeThrough} {
		local := input
		local.Mode = mode
		local.TargetNodeID = "annotate"
		model.clips = 0
		response := call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, mode, testDatasetJSON(t, local))
		accepted := workflowResponse[flowrun.View](t, response, http.StatusAccepted)
		result := finishCacheRun(t, ctx, routes, restarted, path+"/runs", accepted.ID)
		if result.Status != "COMPLETED" || result.ResultID != "" || len(result.Steps) != 2 || model.clips != 2 {
			t.Fatalf("%s 应逐条执行且不发布共享数据集，实际 %s/%s", mode, result.Status, result.Code)
		}
	}

	expired := submit("expired")
	past := time.Now().Add(-time.Second)
	updated := db.WithContext(ctx).Model(&entity.WorkflowRun{}).
		Where("workspace_id = ? AND id = ? AND status = ?", domain.WorkspaceID, expired.ID, "PENDING").
		Updates(map[string]any{"deadline_at": past, "next_at": past})
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatal("无法移动测试运行时钟")
	}
	runQueuedStep(t, ctx, restarted)
	if result := read(expired.ID); result.Status != "FAILED" || result.Code != "TIMEOUT" || result.ResultID != "" || model.clips != 2 {
		t.Fatal("超时运行不可发片段或发布")
	}

	// 模拟记录派发后进程退出，接管必须沿用原任务并拒绝重发。
	interrupted := submit("interrupted")
	runQueuedStep(t, ctx, restarted)
	// 接管测试只推进当前运行的子任务时钟，避免应用与数据库的微小时差导致空领。
	var interruptedStep entity.WorkflowRunStep
	err = db.WithContext(ctx).
		Where("workspace_id = ? AND run_id = ? AND task_id IS NOT NULL", domain.WorkspaceID, interrupted.ID).
		Take(&interruptedStep).Error
	if err != nil || interruptedStep.TaskID == nil {
		t.Fatalf("缺少视频子任务检查点：%v", err)
	}
	expireTaskClock(t, db, *interruptedStep.TaskID, "next_poll_at")
	claimed, err := store.NewTaskQueueRepository(database).Claim(ctx, domain.WorkspaceID)
	if err != nil || claimed.Operator == nil || claimed.Operator.Purpose != "workflow" || claimed.Operator.ID != *interruptedStep.TaskID {
		t.Fatalf("没有领取视频子任务：%v", err)
	}
	task := *claimed.Operator
	if err := store.NewOperatorTaskRepository(database).MarkTaskDispatch(ctx, task, nil); err != nil {
		t.Fatal(err)
	}
	expireTaskClock(t, db, task.ID, "lease_until")
	runQueuedStep(t, ctx, restarted)
	runQueuedStep(t, ctx, restarted)
	failure := read(interrupted.ID)
	if failure.Status != "FAILED" || failure.Code != "MODEL_RESULT_UNKNOWN" || failure.ResultID != "" || model.clips != 2 {
		t.Fatal("接管结果不明的子任务不得重发或发布")
	}
	// 手工续跑也不能重新提交结果未知的请求，即使发起人和录制均一致。
	resume := input
	resume.ResumeID = interrupted.ID
	request := httptest.NewRequest(http.MethodPost, path+"/runs", strings.NewReader(testDatasetJSON(t, resume)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", consoleOrigin)
	request.Header.Set("Idempotency-Key", "resume-unknown")
	request.Header.Set("Authorization", "Bearer "+other)
	denied := httptest.NewRecorder()
	routes.ServeHTTP(denied, request)
	requireStatus(t, denied, http.StatusConflict)
	// 运行只绑定原连接，不能将未派发的片段交给新连接。
	rotated := submit("rotated")
	runQueuedStep(t, ctx, restarted)
	_, err = connections.Save(ctx, domain.WorkspaceID, modelconnection.Update{
		BaseURL:      "https://model.example.test/v1",
		APIKey:       fixtureModelKey + "-changed",
		DefaultModel: "fixture-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	runQueuedStep(t, ctx, restarted)
	runQueuedStep(t, ctx, restarted)
	if result := read(rotated.ID); result.Status != "FAILED" || result.Code != "NO_ALLOWED_ROUTE" || result.ResultID != "" || model.clips != 2 {
		t.Fatalf("更换连接后不得派发或发布，实际 %s/%s", result.Status, result.Code)
	}
	requireIdleQueue(t, ctx, restarted)
	for _, field := range []string{queued.ID, "model_connection_missing", "workflow.step_queued", "workflow.clip_requested", "operator.dispatch_recorded", task.ID, "MODEL_RESULT_UNKNOWN"} {
		if !strings.Contains(events.String(), field) {
			t.Fatalf("日志缺少可关联的排队或执行阶段：%s", field)
		}
	}
	for _, private := range []string{fixtureModelKey, "data:video/mp4;base64,", "fixture-episode-0", "model.example.test", datasetRoot.Prefix} {
		if strings.Contains(events.String(), private) {
			t.Fatal("日志包含样本、凭证或私有地址")
		}
	}
}

// workflowVideoModel 仅接收工作流片段，并返回不同的动作标注。
type workflowVideoModel struct {
	t            *testing.T
	clips        int
	timeline     bool
	combined     bool
	sopCandidate string
	invalidArm   bool
}

// respond 验证实际发送的每一帧仅属于本条 Episode。
func (m *workflowVideoModel) respond(request *http.Request) (*http.Response, error) {
	if request.URL.String() != "https://model.example.test/v1/chat/completions" || request.Header.Get("Authorization") != "Bearer "+fixtureModelKey {
		m.t.Fatal("模型请求未使用配置的地址和凭证")
	}
	var body struct {
		Model    string `json:"model"`
		Messages []struct {
			Content []struct {
				Text  string `json:"text"`
				Video struct {
					URL string `json:"url"`
				} `json:"video_url"`
			} `json:"content"`
		} `json:"messages"`
	}
	if json.NewDecoder(request.Body).Decode(&body) != nil || body.Model != "fixture-model" || len(body.Messages) != 1 || len(body.Messages[0].Content) == 0 {
		m.t.Fatal("请求缺少模型或视频")
	}
	url := body.Messages[0].Content[0].Video.URL
	encoded, ok := strings.CutPrefix(url, "data:video/mp4;base64,")
	clip, err := base64.StdEncoding.DecodeString(encoded)
	if m.timeline && ok && err == nil {
		var prompt strings.Builder
		for _, part := range body.Messages[0].Content {
			prompt.WriteString(part.Text)
		}
		return m.timelineResponse(clip, prompt.String())
	}
	episode := m.clips
	if m.combined {
		episode = m.clips % 2
	}
	if !ok || err != nil || episode >= 2 {
		m.t.Fatal("模型必须按顺序收到每条 Episode 的独立片段")
	}
	assertEpisodeColor(m.t, clip, episode == 0)
	label := fmt.Sprintf("fixture-episode-%d", episode)
	summary := fmt.Sprintf(`{"task_description":%q,"segments":[{"start":0,"end":1,"skill":"Pick","description":"fixture","subtask":"夹住方块"}]}`, label)
	var prompt strings.Builder
	for _, part := range body.Messages[0].Content {
		prompt.WriteString(part.Text)
	}
	if m.sopCandidate != "" {
		if !strings.Contains(prompt.String(), m.sopCandidate) {
			m.t.Fatal("候选步骤未传给 SOP 算子")
		}
		summary = fmt.Sprintf(`{"segments":[{"start":0,"end":1,"description":%q}]}`, m.sopCandidate)
	}
	if m.combined {
		if m.clips < 2 {
			summary = fmt.Sprintf(`{"objects":[{"category":"杯子","instances":[{"id":"obj_001","name":%q,"description":"杯子","interactions":[{"start":0,"end":1,"arm":"unknown","evidence":"拿起杯子"}]}]}]}`, label)
		} else {
			if !strings.Contains(prompt.String(), label) || strings.Contains(prompt.String(), fmt.Sprintf("fixture-episode-%d", 1-episode)) {
				m.t.Fatal("动作提示必须只包含本条 Episode 的物品识别结果")
			}
		}
	}
	if m.invalidArm {
		summary = strings.Replace(summary, `"arm":"unknown"`, `"arm":"private-invalid-value"`, 1)
	}
	m.clips++
	response := fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%s}}]}`, mustJSONText(m.t, summary))
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response)), Header: make(http.Header)}, nil
}

// mockVideoWorkflow 只在测试 schema 保存虚构连接，由 HTTP 替身接收请求。
func mockVideoWorkflow(t *testing.T, model *workflowVideoModel) (http.Handler, *taskqueue.Pool, string) {
	t.Helper()
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	seconds := episodeSeconds
	if model.timeline {
		seconds = 16
	}
	objects := videoRecording(t, seconds)
	client := &http.Client{Transport: annotationTransport(model.respond)}
	routes, pool := assembleRoutesWithWorkflows(t, db, objects, client, annotationResolver{}, 1)
	connections, err := store.NewModelConnectionRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	_, err = connections.Save(t.Context(), domain.WorkspaceID, modelconnection.Update{
		BaseURL:      "https://model.example.test/v1",
		APIKey:       fixtureModelKey,
		DefaultModel: "fixture-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	return routes, pool, workflowRecording(t, db, routes)
}

// objectAndActionNodes 在画布上显式连接两个独立算子，物品输出只作为同一条录制的动作提示。
func objectAndActionNodes() []graph.Node {
	return []graph.Node{
		{ID: "objects", Ref: worknode.Ref{ID: "system:" + objectTask, Version: 2}},
		{
			ID:  "motion",
			Ref: worknode.Ref{ID: "system:" + actionTask, Version: 2},
			Steps: fixtureBindings("run", binding.Input{
				Source: "upstream", NodeID: "objects", Output: objectTask, Target: "/prompt_context",
			}),
		},
	}
}

// TestWorkflowObjectActions 在 HTTP 替身中检查两个工作节点跨两条视频传递提示并写回结果。
func TestWorkflowObjectActions(t *testing.T) {
	model := &workflowVideoModel{t: t, combined: true}
	routes, pool, datasetID := mockVideoWorkflow(t, model)
	change := workflow.Change{
		Name: "物品与动作",
		Graph: graph.Canvas{
			Nodes: objectAndActionNodes(),
			Edges: []graph.Edge{
				{From: "input", To: "objects"},
				{From: "objects", To: "motion"},
				{From: "motion", To: "output"},
			},
		},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: datasetID}
	response := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "both", testDatasetJSON(t, input))
	accepted := workflowResponse[flowrun.View](t, response, http.StatusAccepted)
	result := finishCacheRun(t, t.Context(), routes, pool, path, accepted.ID)
	if result.Status != "COMPLETED" || result.ResultID == "" || len(result.Steps) != 4 || model.clips != 4 {
		t.Fatalf("两条录制各运行两个算子，实际 %s/%s，片段数 %d", result.Status, result.Code, model.clips)
	}
	previewPath := consoleDatasets + "/" + result.ResultID + "/preview"
	preview := workflowResponse[dataset.Preview](t, call(routes, http.MethodGet, previewPath, consoleToken, "", "", ""), http.StatusOK)
	if len(preview.Samples) != 2 {
		t.Fatal("结果应保留两条录制")
	}
	for i, sample := range preview.Samples {
		if len(sample.Annotations) != 2 || len(sample.Episode.ActionSegments) != 1 {
			t.Fatal("每条录制应保留物品、动作和时间轴")
		}
		for j, field := range []string{objectTask, actionTask} {
			annotation := sample.Annotations[j]
			if annotation.Field != field || !strings.Contains(annotation.Text, fmt.Sprintf("fixture-episode-%d", i)) {
				t.Fatal("节点结果的字段或 Episode 不符")
			}
		}
	}
}

// TestWorkflowObjectFailure 拒绝不合契约的物品标注，不执行动作节点，也不转发上游原文。
func TestWorkflowObjectFailure(t *testing.T) {
	model := &workflowVideoModel{t: t, combined: true, invalidArm: true}
	routes, pool, id := mockVideoWorkflow(t, model)
	flow := createWorkflowJSON(t, routes, "testdata/workflows/objects-motion.json")
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: id, Parallelism: 1}
	response := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "invalid-arm", testDatasetJSON(t, input))
	accepted := workflowResponse[flowrun.View](t, response, http.StatusAccepted)
	result := finishCacheRun(t, t.Context(), routes, pool, path, accepted.ID)
	if result.Status != "FAILED" || result.Code != "OPERATOR_OUTPUT_INVALID" || result.ResultID != "" || len(result.Steps) != 4 || model.clips != 1 {
		t.Fatalf("错误结算 %s %s，外发 %d 次", result.Status, result.Code, model.clips)
	}
	first := result.Steps[0]
	if first.Status != "FAILED" || first.Output != nil || first.Code != result.Code || !strings.Contains(first.Message, "arm") || strings.Contains(first.Message, "private-invalid-value") {
		t.Fatal("失败步骤没有返回安全的 arm 诊断")
	}
	for _, step := range result.Steps[1:] {
		if step.Output != nil || step.Message != "" || step.Status != "PENDING" {
			t.Fatal("后续步骤不能执行或继承失败原因")
		}
	}
}

// TestWorkflowSOP 检查候选清单不合法时零派发，修正后同一画布可以直接运行并发布。
func TestWorkflowSOP(t *testing.T) {
	model := &workflowVideoModel{t: t, sopCandidate: "放下盒子"}
	routes, pool, datasetID := mockVideoWorkflow(t, model)
	node := graph.Node{
		ID:    "sop",
		Ref:   worknode.Ref{ID: "system:" + sopTask, Version: 2},
		Steps: fixtureBindings("run", binding.Input{Source: "literal", Target: "/candidates", Value: []byte(`["重复","重复"]`)}),
	}
	change := workflow.Change{
		Name: "SOP 标注",
		Graph: graph.Canvas{
			Nodes: []graph.Node{node},
			Edges: []graph.Edge{{From: "input", To: "sop"}, {From: "sop", To: "output"}},
		},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: datasetID}
	bad := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "bad-sop", testDatasetJSON(t, input))
	problem := workflowResponse[domain.Error](t, bad, http.StatusUnprocessableEntity)
	if problem.NodeID != "sop" || model.clips != 0 {
		t.Fatal("候选错误应定位到工作节点并阻止派发")
	}
	requireIdleQueue(t, t.Context(), pool)
	flow.Graph.Nodes[0].Steps[0].Bindings[0].Value = []byte(`["放下盒子"]`)
	input.Revision = updateCacheGraph(t, routes, flow).Revision
	response := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "fixed-sop", testDatasetJSON(t, input))
	accepted := workflowResponse[flowrun.View](t, response, http.StatusAccepted)
	result := finishCacheRun(t, t.Context(), routes, pool, path, accepted.ID)
	if result.Status != "COMPLETED" || result.ResultID == "" || len(result.Steps) != 2 || model.clips != 2 {
		t.Fatalf("修正后应逐条运行 SOP 并发布，实际 %s/%s", result.Status, result.Code)
	}
	for _, step := range result.Steps {
		if step.Output == nil || step.Output.Field != sopTask || !strings.Contains(step.Output.Text, model.sopCandidate) {
			t.Fatal("SOP 结果未保留原候选描述")
		}
	}
}
