// 本文件通过控制台实际路由、PostgreSQL、双色视频和显式模型替身验证字段绑定与续跑。
package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
)

// timelineResponse 核对前八次窗口推理及最后两次整条质检的帧数、来源与相对时间。
func (m *workflowVideoModel) timelineResponse(clip []byte, prompt string) (*http.Response, error) {
	m.t.Helper()
	episode := m.clips % 4 / 2
	length := 8
	audit := m.clips >= 8
	if audit {
		episode = m.clips - 8
		length = 16
	}
	if episode > 1 {
		m.t.Fatal("发生额外外发")
	}
	assertClipColor(m.t, clip, episode == 0, length*recordingFPS)
	label := []string{"拿杯", "翻书"}[episode]
	other := []string{"翻书", "拿杯"}[episode]
	var summary string
	switch {
	case audit:
		if !strings.Contains(prompt, "请"+label) || strings.Contains(prompt, other) || !strings.Contains(prompt, fmt.Sprintf(`"start":%d`, 9+episode)) || !strings.Contains(prompt, fmt.Sprintf(`"end":%d`, 11+episode)) {
			m.t.Fatal("质检没有收到本条合并后的动作时间")
		}
		summary = `{"reviews":[{"index":1,"verdict":"PASS","evidence":"动作可见","issues":[]}]}`
	case m.clips < 4:
		summary = fmt.Sprintf(`{"objects":[{"category":"物品","instances":[{"id":"obj_001","name":%q,"description":"物品","interactions":[{"start":1,"end":2,"arm":"unknown","evidence":"接触物品"}]}]}]}`, label)
	default:
		if !strings.Contains(prompt, label) || strings.Contains(prompt, other) {
			m.t.Fatal("物品提示跨条或缺失")
		}
		segments := "[]"
		if m.clips%2 == 1 {
			segments = fmt.Sprintf(`[{"start":%d,"end":%d,"skill":"Pick","description":%q,"subtask":%q}]`, 1+episode, 3+episode, label, "请"+label)
		}
		summary = fmt.Sprintf(`{"task_description":%q,"segments":%s}`, label, segments)
	}
	m.clips++
	response := fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%s}}]}`, mustJSONText(m.t, summary))
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(response)),
		Header:     make(http.Header),
	}, nil
}

// TestWorkflowTimelineContract 误绑完整结果时零外发，修复后逐条执行，预检与幂等重放均无副作用。
func TestWorkflowTimelineContract(t *testing.T) {
	model := &workflowVideoModel{t: t, timeline: true}
	routes, pool, dataset := mockVideoWorkflow(t, model)
	selected := binding.Step{
		Key: "run", Template: "action_timeline",
		Bindings: []binding.Input{
			{Target: "/video", Source: "camera", Camera: "cam"},
			{Target: "/model_name", Source: "default_model"},
			{Target: "/inputs/annotation", Source: "upstream", NodeID: "motion", Output: actionTask},
			{Target: "/inputs/audit_rule", Source: "literal", Value: []byte(`"检查动作边界"`)},
		},
	}
	change := workflow.Change{Name: "分窗标注与整条质检", Graph: graph.Canvas{
		Nodes: append(objectAndActionNodes(), graph.Node{
			ID: "inspect", Ref: worknode.Ref{ID: "system:embodied_annotation_quality_check", Version: 2},
			Steps: []binding.Step{selected},
		}),
		Edges: []graph.Edge{
			{From: "input", To: "objects"},
			{From: "objects", To: "motion"},
			{From: "motion", To: "inspect"},
			{From: "inspect", To: "output"},
		},
	}}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID
	input := flowrun.Request{Revision: flow.Revision, DatasetID: dataset}
	// preflight 始终查询已保存版本，拒绝越权和跨原点访问。
	preflight := func() flowrun.Preflight {
		t.Helper()
		res := call(routes, http.MethodPost, path+"/preflight", consoleToken, consoleOrigin, "", testDatasetJSON(t, input))
		return workflowResponse[flowrun.Preflight](t, res, http.StatusOK)
	}
	requireStatus(t, call(routes, http.MethodPost, path+"/preflight", "", consoleOrigin, "", testDatasetJSON(t, input)), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, path+"/preflight", "", "", "", testDatasetJSON(t, input)), http.StatusForbidden)
	requireStatus(t, call(routes, http.MethodPost, path+"/preflight", consoleToken, "https://other.example.test", "", testDatasetJSON(t, input)), http.StatusForbidden)
	bad := preflight()
	if bad.Runnable || len(bad.Issues) != 1 || bad.Issues[0].Count != 2 || bad.Issues[0].Target != "/inputs/annotation" || bad.Issues[0].NodeID != "inspect" {
		t.Fatal("预检未定位错误的质检来源")
	}
	requireStatus(t, call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "bad-field", testDatasetJSON(t, input)), http.StatusUnprocessableEntity)
	flow.Graph.Nodes[2].Steps[0].Bindings[2].Path = "/segments"
	input.Revision = updateCacheGraph(t, routes, flow).Revision
	preview := preflight()
	if !preview.Runnable || preview.Steps != 10 || preview.Submissions != 10 || preview.Episodes != 2 || preview.Basis == "" {
		t.Fatalf("预检预算错误 %+v", preview)
	}
	input.Basis = "outdated"
	requireStatus(t, call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "stale", testDatasetJSON(t, input)), http.StatusConflict)
	requireIdleQueue(t, t.Context(), pool)
	if model.clips != 0 {
		t.Fatal("预检期间存在外发")
	}
	input.Basis = preview.Basis
	body := testDatasetJSON(t, input)
	accepted := call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "timeline", body)
	run := workflowResponse[flowrun.View](t, accepted, http.StatusAccepted)
	result := finishCacheRun(t, t.Context(), routes, pool, path+"/runs", run.ID)
	if result.Status != "COMPLETED" || result.ResultID == "" || model.clips != 10 {
		t.Fatalf("质检链路未完成 %s %s，共外发 %d 次", result.Status, result.Code, model.clips)
	}
	replay := call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "timeline", body)
	if workflowResponse[flowrun.View](t, replay, http.StatusAccepted).ID != run.ID {
		t.Fatal("重放产生另一条运行")
	}
	requireIdleQueue(t, t.Context(), pool)
}

// largeResult 仅在模拟外发后生成独立任务允许但无法写入标注的文本。
type largeResult struct {
	// resumableOperator 提供独立校验与查询替身。
	resumableOperator
}

// Submit 提交派发标记后记录外发次数。
func (m *largeResult) Submit(ctx context.Context, call operator.TaskCall) (operator.Submission, error) {
	if err := call.BeforeDispatch(ctx); err != nil {
		return operator.Submission{}, err
	}
	m.submits++
	output, err := json.Marshal(strings.Repeat("x", 65537))
	return operator.Submission{Output: output}, err
}

// TestWorkflowProjectionNoRedispatch 保留成功子任务，重建执行器和人工续跑均不得再次外发。
func TestWorkflowProjectionNoRedispatch(t *testing.T) {
	db := newMemberTestDatabase(t)
	objects := newEpisodeStorage(t)
	remote := &largeResult{}
	reg := operator.Registration{Definition: resumableDefinition(), Implementation: remote}
	routes, pool := workflowPoolFixture(t, db, objects, 1, reg)
	change := workflow.Change{Name: "超限结果", Graph: graph.Canvas{
		Nodes: []graph.Node{{ID: "remote", Ref: worknode.Ref{ID: "system:" + remoteTask, Version: 1}}},
		Edges: []graph.Edge{{From: "input", To: "remote"}, {From: "remote", To: "output"}},
	}}
	flow := workflowResponse[workflow.Detail](t, call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change)), http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	accepted := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "oversize", testDatasetJSON(t, input))
	run := workflowResponse[flowrun.View](t, accepted, http.StatusAccepted)
	runQueuedStep(t, t.Context(), pool)
	runQueuedStep(t, t.Context(), pool)
	routes, pool = workflowPoolFixture(t, db, objects, 1, reg)
	failed := finishCacheRun(t, t.Context(), routes, pool, path, run.ID)
	if failed.Code != "PROJECTION_INVALID" || failed.ResultID != "" {
		t.Fatalf("投影失败状态错误 %s", failed.Code)
	}
	input.ResumeID = run.ID
	retry := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "resume-large", testDatasetJSON(t, input))
	problem := workflowResponse[domain.Error](t, retry, http.StatusConflict)
	if problem.Field != "resume_run_id" || remote.submits != 1 {
		t.Fatal("超限原回执不得重新提交")
	}
	assertWorkflowTaskCount(t, db, 1)
	requireIdleQueue(t, t.Context(), pool)
}
