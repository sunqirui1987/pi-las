// 本文件以真实 PostgreSQL 验证字段绑定、局部执行和节点缓存。
package router_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
	"gorm.io/gorm"
)

// TestWorkflowNodeCache 验证本人缓存、同 Episode 字段、选择性失效以及失败后恢复。
func TestWorkflowNodeCache(t *testing.T) {
	db := newMemberTestDatabase(t)
	var events bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&events))
	objects := newEpisodeStorage(t)
	routes, pool := workflowFixture(t, db, objects)
	flow := saveFixtureWorkflow(t, routes)
	dataID := workflowRecording(t, db, routes)
	second := graph.Node{ID: "second", Ref: flow.Graph.Nodes[0].Ref, X: 250,
		Steps: fixtureBindings("run", binding.Input{Source: "upstream", NodeID: "greet", Output: "greeting"}),
	}
	flow.Graph.Nodes = append(flow.Graph.Nodes, second)
	flow.Graph.Edges[1].To = second.ID
	flow = updateCacheGraph(t, routes, flow)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: dataID, Mode: graph.ModeNode, TargetNodeID: second.ID}
	// post 始终发送当前场景配置的输入和运行范围。
	post := func(key string) *httptest.ResponseRecorder {
		return call(routes, http.MethodPost, path, consoleToken, consoleOrigin, key, testDatasetJSON(t, input))
	}
	// complete 将已受理回执推进至终态。
	complete := func(key string) flowrun.View {
		accepted := workflowResponse[flowrun.View](t, post(key), http.StatusAccepted)
		return finishCacheRun(t, ctx, routes, pool, path, accepted.ID)
	}
	cold := workflowResponse[domain.Error](t, post("cold"), http.StatusConflict)
	if cold.Code != "UPSTREAM_CACHE_MISSING" || cold.NodeID != "greet" || cold.Affected != 2 {
		t.Fatal("冷缓存必须指出具体上游和受影响的 Episode 数量")
	}
	empty := workflowResponse[struct{ Items []flowrun.View }](t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusOK)
	if len(empty.Items) != 0 {
		t.Fatal("预检拒绝不应留下运行回执")
	}
	assertWorkflowTaskCount(t, db, 0)
	input.Mode = graph.ModeThrough
	accepted := workflowResponse[flowrun.View](t, post("through"), http.StatusAccepted)
	input.Mode = graph.ModeNode
	active := workflowResponse[domain.Error](t, post("active"), http.StatusConflict)
	if active.Code != "WORKFLOW_ACTIVE" || active.RunID != accepted.ID {
		t.Fatal("并发运行应指向本人已有的回执")
	}
	partial := finishCacheRun(t, ctx, routes, pool, path, accepted.ID)
	assertCacheRun(t, partial, []bool{false, false, false, false}, "Hello, Hello, 1!!", false)
	if partial.Layout == nil || len(partial.Layout.Nodes) != 2 || len(partial.Layout.Episodes) != 2 {
		t.Fatal("运行回执缺少固定节点布局和 Episode 编号")
	}
	assertWorkflowTaskCount(t, db, 4)
	_, pool = workflowFixture(t, db, objects)
	accepted = workflowResponse[flowrun.View](t, post("cold"), http.StatusAccepted)
	replayed := workflowResponse[flowrun.View](t, post("cold"), http.StatusAccepted)
	if replayed.ID != accepted.ID {
		t.Fatal("局部运行重放必须返回原回执")
	}
	forced := finishCacheRun(t, ctx, routes, pool, path, accepted.ID)
	assertCacheRun(t, forced, []bool{true, true, false, false}, "Hello, Hello, 1!!", false)
	assertWorkflowTaskCount(t, db, 6)
	other := workflowOtherMember(t, db)
	requireStatus(t, accountCall(routes, http.MethodGet, path+"/"+forced.ID, other, "", ""), http.StatusNotFound)
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(testDatasetJSON(t, input)))
	request.Header.Set("Authorization", "Bearer "+other)
	request.Header.Set("Origin", consoleOrigin)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "other-cold")
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	if problem := workflowResponse[domain.Error](t, response, http.StatusConflict); problem.Code != "UPSTREAM_CACHE_MISSING" {
		t.Fatal("成员不能复用其他成员的产物")
	}

	flow.Graph.Edges = append(flow.Graph.Edges, graph.Edge{From: second.ID, To: "output"})
	flow.Graph.Nodes[0].X = 100
	flow = updateCacheGraph(t, routes, flow)
	input = flowrun.Request{Revision: flow.Revision, DatasetID: dataID, Mode: graph.ModeAll}
	full := complete("all")
	assertCacheRun(t, full, []bool{true, true, true, true}, "Hello, Hello, 1!!", true)
	assertWorkflowTaskCount(t, db, 6)
	previewPath := consoleDatasets + "/" + full.ResultID + "/preview"
	preview := workflowResponse[dataset.Preview](t, call(routes, http.MethodGet, previewPath, consoleToken, "", "", ""), http.StatusOK)
	annotations := preview.Samples[1].Annotations
	if len(annotations) != 2 || annotations[0].ID == annotations[1].ID {
		t.Fatal("两个实例的同名输出必须保留各自的数据集标注")
	}
	flow.Graph.Nodes[0].Steps = fixtureBindings("run", binding.Input{Source: "literal", Value: []byte(`"updated"`)})
	flow = updateCacheGraph(t, routes, flow)
	input.Revision = flow.Revision
	assertCacheRun(t, complete("changed"), []bool{false, false, false, false}, "Hello, Hello, updated!!", true)
	assertWorkflowTaskCount(t, db, 10)
	flow.Graph.Nodes[1].Steps[0].Bindings[0] = binding.Input{Source: "literal", Value: []byte(`"only downstream"`)}
	flow = updateCacheGraph(t, routes, flow)
	input.Revision = flow.Revision
	assertCacheRun(t, complete("downstream"), []bool{true, true, false, false}, "Hello, only downstream!", true)
	assertWorkflowTaskCount(t, db, 12)

	flow.Graph.Nodes[0].Steps[0].Bindings[0] = binding.Input{Source: "annotation", AnnotationID: annotations[1].ID}
	flow = updateCacheGraph(t, routes, flow)
	input = flowrun.Request{Revision: flow.Revision, DatasetID: full.ResultID, Mode: graph.ModeNode, TargetNodeID: "greet"}
	assertCacheRun(t, complete("annotation"), []bool{false, false}, "Hello, Hello, Hello, 1!!!", false)
	assertWorkflowTaskCount(t, db, 14)

	flow.Graph.Nodes[0].Steps[0].Bindings[0] = binding.Input{Source: "literal", Value: []byte(`"` + strings.Repeat("a", 80) + `"`)}
	flow.Graph.Nodes[1].Steps[0].Bindings[0] = binding.Input{Source: "upstream", NodeID: "greet", Output: "greeting"}
	flow = updateCacheGraph(t, routes, flow)
	input = flowrun.Request{Revision: flow.Revision, DatasetID: dataID, Mode: graph.ModeAll}
	failed := complete("bad-chain")
	if failed.Status != "FAILED" || failed.Code != "INVALID_INPUT" || failed.ResultID != "" || len(failed.Steps) != 4 ||
		failed.Steps[0].Output == nil || failed.Steps[1].Output == nil || failed.Steps[2].Output != nil || failed.Steps[3].Status != "PENDING" {
		t.Fatal("下游失败必须保留上游结果并区分失败与未执行的步骤")
	}
	input.Mode = graph.ModeThrough
	input.TargetNodeID = "greet"
	assertCacheRun(t, complete("recover-prefix"), []bool{true, true}, "Hello, "+strings.Repeat("a", 80)+"!", false)
	assertWorkflowTaskCount(t, db, 16)
	assertCacheEvents(t, events.String(), partial.ID, full.ID, failed.ID)
}

// assertCacheEvents 核对已提交命中和终态的编号、范围与脱敏。
func assertCacheEvents(t *testing.T, events, sourceID, fullID, failedID string) {
	t.Helper()
	var reused, completed, failed bool
	for _, line := range strings.Split(events, "\n") {
		switch {
		case strings.Contains(line, "workflow.node_reused"):
			reused = reused || strings.Contains(line, `"source_run_id":"`+sourceID+`"`)
		case strings.Contains(line, "workflow.completed") && strings.Contains(line, fullID):
			completed = strings.Contains(line, `"reused_episodes":4`) && strings.Contains(line, `"calculated_episodes":0`)
		case strings.Contains(line, "workflow.failed") && strings.Contains(line, failedID):
			failed = strings.Contains(line, "INVALID_INPUT") && strings.Contains(line, `"node_id":"second"`)
		}
	}
	if !reused || !completed || !failed {
		t.Fatal("节点缓存日志缺少已提交的来源、统计或失败定位")
	}
	for _, value := range []string{"only downstream", strings.Repeat("a", 80), consoleToken, "fixture-sk", datasetRoot.Prefix} {
		if strings.Contains(events, value) {
			t.Fatal("节点缓存日志不应输出业务值、路径或凭证")
		}
	}
}

// updateCacheGraph 保存测试定义，并返回服务端确认的新修订。
func updateCacheGraph(t *testing.T, routes http.Handler, flow workflow.Detail) workflow.Detail {
	t.Helper()
	change := workflow.Change{Name: flow.Name, Revision: flow.Revision, Graph: flow.Graph}
	response := call(routes, http.MethodPut, consoleWorkflows+"/"+flow.ID, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	return workflowResponse[workflow.Detail](t, response, http.StatusOK)
}

// finishCacheRun 逐步推进共享执行队列，直到指定回执进入持久化终态。
func finishCacheRun(t *testing.T, ctx context.Context, routes http.Handler, pool *taskqueue.Pool, path, id string) flowrun.View {
	t.Helper()
	for range 32 {
		run := workflowResponse[flowrun.View](t, call(routes, http.MethodGet, path+"/"+id, consoleToken, "", "", ""), http.StatusOK)
		if run.Status == "COMPLETED" || run.Status == "FAILED" {
			return run
		}
		runQueuedStep(t, ctx, pool)
	}
	t.Fatal("工作流队列未在有界步骤内进入终态")
	return flowrun.View{}
}

// assertCacheRun 对照复用标识、最后一条 Episode 输出及发布边界。
func assertCacheRun(t *testing.T, run flowrun.View, reused []bool, lastText string, published bool) {
	t.Helper()
	if run.Status != "COMPLETED" || len(run.Steps) != len(reused) || (run.ResultID != "") != published {
		t.Fatalf("终态、步骤数或发布范围不符：%s %s，步骤 %d", run.Status, run.Code, len(run.Steps))
	}
	for index, step := range run.Steps {
		expectedType := "string"
		if step.OperatorID == "test.Projection" {
			expectedType = "object"
		}
		if step.Reused != reused[index] || step.Output == nil || step.Output.Type != expectedType {
			t.Fatalf("第 %d 步复用状态或已提交的文本不符", index+1)
		}
	}
	if run.Steps[len(run.Steps)-1].Output.Text != lastText {
		t.Fatal("最后一条 Episode 的命名输出与绑定不匹配")
	}
}

// assertWorkflowTaskCount 验证命中没有重复提交算子。
func assertWorkflowTaskCount(t *testing.T, db *gorm.DB, expected int64) {
	t.Helper()
	var count int64
	err := db.WithContext(t.Context()).Model(&entity.OperatorTask{}).Where("workspace_id = ? AND purpose = ?", domain.WorkspaceID, "workflow").Count(&count).Error
	if err != nil || count != expected {
		t.Fatalf("内部算子任务数应为 %d，实际 %d：%v", expected, count, err)
	}
}

// fixtureBindings 构造只有一个已选择步骤的测试节点。
func fixtureBindings(key string, b ...binding.Input) []binding.Step {
	return []binding.Step{{Key: key, Bindings: b}}
}
