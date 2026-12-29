// 本文件用临时登记的算子验证工作节点按契约逐条执行，无需在编排中登记算子 ID。
package router_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// episodeProjection 仅接受声明的公开字段，返回可被下一步继续消费的 JSON。
type episodeProjection struct{}

// ValidateInput 拒绝未经投影的额外字段。
func (*episodeProjection) ValidateInput(input json.RawMessage) error {
	var fields struct {
		Index *int64 `json:"episode_index"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(input)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&fields) != nil || fields.Index == nil {
		return domain.Problem("INVALID_INPUT", "data", "请提供单条编号")
	}
	return nil
}

// Submit 保留原始数字和对象形状供后续步骤校验。
func (*episodeProjection) Submit(_ context.Context, call operator.TaskCall) (operator.Submission, error) {
	return operator.Submission{Output: call.Input}, nil
}

// Poll 同步测试算子不应进入续查路径。
func (*episodeProjection) Poll(context.Context, string) (operator.PollResult, error) {
	return operator.PollResult{}, errors.New("同步步骤不应续查")
}

// TestWorkflowEpisodeMapping 验证新增算子的资格、同条前序传递、类型拒绝与结果归属。
func TestWorkflowEpisodeMapping(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	const id = "test.Projection"
	const example = `{"episode_index":0}`
	registration := operator.Registration{
		Definition: operator.TaskDefinition{
			TaskSummary:   operator.TaskSummary{ID: id, Name: "投影样本"},
			InputType:     "object",
			Parameters:    []operator.Parameter{{Name: "episode_index", Type: "number", Required: true}},
			Example:       json.RawMessage(example),
			ExampleOutput: json.RawMessage(example),
		},
		Implementation: &episodeProjection{},
	}
	projection := worknode.Definition{
		Ref:  worknode.Ref{ID: "projection", Version: 1},
		Name: "逐条整理",
		Spec: worknode.Spec{Steps: []worknode.Step{
			{OperatorID: id, Source: "episode", Output: "project"},
			{OperatorID: id, Source: "previous", Field: "project", Output: "copy"},
		}},
	}
	routes, pool := assembleRoutesWithNodes(t, db, newEpisodeStorage(t), modelconnection.NewHTTPClient(), net.DefaultResolver, 1, []worknode.Definition{projection}, registration)
	// readNode 通过画布实际使用的入口读取默认节点。
	readNode := func() worknode.Detail {
		t.Helper()
		response := call(routes, http.MethodGet, "/internal/work-nodes/system:"+id, consoleToken, "", "", "")
		return workflowResponse[worknode.Detail](t, response, http.StatusOK)
	}
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "before-node", id, example, false), http.StatusForbidden)
	node := readNode()
	if !node.Ready || len(node.Fields) != 1 || node.Fields[0].JSONType != "object" || !worknode.ValidField(node.Fields[0].Output) {
		t.Fatal("默认节点应按契约生成可绑定的字段")
	}
	response := call(routes, http.MethodGet, "/internal/work-nodes/projection", consoleToken, "", "", "")
	published := workflowResponse[worknode.Detail](t, response, http.StatusOK)
	if published.Ref != projection.Ref || len(published.Spec.Steps) != 2 {
		t.Fatal("画布应按代码声明读取组合节点")
	}
	for method, path := range map[string]string{
		http.MethodPost: "/internal/work-nodes",
		http.MethodPut:  "/internal/work-nodes/projection",
	} {
		requireStatus(t, call(routes, method, path, consoleToken, consoleOrigin, "", "{}"), http.StatusMethodNotAllowed)
	}
	change := workflow.Change{
		Name: "逐条整理",
		Graph: workflow.Graph{
			Nodes: []workflow.Node{{ID: "clean", Ref: published.Ref}},
			Edges: []workflow.Edge{{From: "input", To: "clean"}, {From: "clean", To: "output"}},
		},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := workflow.RunRequest{DatasetID: workflowRecording(t, db, routes), Revision: flow.Revision}
	accepted := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "map", testDatasetJSON(t, input))
	run := workflowResponse[workflow.RunView](t, accepted, http.StatusAccepted)
	result := finishCacheRun(t, t.Context(), routes, pool, path, run.ID)
	assertCacheRun(t, result, []bool{false, false, false, false}, `{"episode_index":1}`, true)
	preview := call(routes, http.MethodGet, consoleDatasets+"/"+result.ResultID+"/preview", consoleToken, "", "", "")
	samples := workflowResponse[dataset.Preview](t, preview, http.StatusOK).Samples
	if len(samples) != 2 {
		t.Fatal("结果数据集丢失样本")
	}
	for index, sample := range samples {
		want := fmt.Sprintf(`{"episode_index":%d}`, index)
		if len(sample.Annotations) != 2 || sample.Annotations[0].Text != want || sample.Annotations[1].Text != want {
			t.Fatal("前序输出必须只在对应的 Episode 中传递")
		}
	}
	flow.Graph.Nodes[0].Bindings = map[string]worknode.InputBinding{"project": {Source: "literal", Text: "[]"}}
	input.Revision = updateCacheGraph(t, routes, flow).Revision
	rejected := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "bad", testDatasetJSON(t, input))
	problem := workflowResponse[domain.Error](t, rejected, http.StatusUnprocessableEntity)
	if problem.NodeID != "clean" || !strings.Contains(problem.Message, "Episode 0") {
		t.Fatal("预检应定位类型不匹配的步骤和样本")
	}
	assertWorkflowTaskCount(t, db, 4)
	// 工作节点运行成功不会给同一算子开通独立接口。
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "after-node", id, example, false), http.StatusForbidden)
}

// TestWorkflowAsyncMapping 模拟无视频的异步算子，直接执行后仅续查已确认的上游编号。
func TestWorkflowAsyncMapping(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	objects := newEpisodeStorage(t)
	remote := &resumableOperator{}
	registration := operator.Registration{Definition: resumableDefinition(), Implementation: remote}
	routes, pool := workflowPoolFixture(t, db, objects, 1, registration)
	test := submitOperator(routes, testOperators, consoleToken, "remote", remoteTask, "null", true)
	receipt := taskReceipt(t, test, http.StatusAccepted, "PENDING")
	runQueuedStep(t, t.Context(), pool)
	for range 2 {
		expireTaskClock(t, db, receipt.Metadata.ID, "next_poll_at")
		runQueuedStep(t, t.Context(), pool)
	}
	change := workflow.Change{
		Name: "异步标注",
		Graph: workflow.Graph{
			Nodes: []workflow.Node{{ID: "remote", Ref: worknode.Ref{ID: "system:" + remoteTask, Version: 1}}},
			Edges: []workflow.Edge{{From: "input", To: "remote"}, {From: "remote", To: "output"}},
		},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID
	input := workflow.RunRequest{DatasetID: workflowRecording(t, db, routes), Revision: flow.Revision}
	accepted := call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "async", testDatasetJSON(t, input))
	run := workflowResponse[workflow.RunView](t, accepted, http.StatusAccepted)
	if run.Status != "PENDING" || run.Code != "" {
		t.Fatal("异步算子应直接排队")
	}
	for index := range 2 {
		runQueuedStep(t, t.Context(), pool)
		runQueuedStep(t, t.Context(), pool)
		var task entity.OperatorTask
		err := db.WithContext(t.Context()).Where("workspace_id = ? AND purpose = ? AND status = ?", domain.WorkspaceID, "workflow", "RUNNING").Take(&task).Error
		if err != nil || task.UpstreamID != "upstream_fixture_id" || remote.submits != index+2 {
			t.Fatalf("缺少可靠的异步检查点：%v", err)
		}
		_, pool = workflowPoolFixture(t, db, objects, 1, registration)
		// 将原任务排在父运行之前，重建执行池后只能查询该任务。
		updated := db.WithContext(t.Context()).Model(&entity.OperatorTask{}).
			Where("workspace_id = ? AND id = ? AND status = ?", domain.WorkspaceID, task.ID, "RUNNING").
			Update("next_poll_at", time.Now().Add(-time.Minute))
		if updated.Error != nil || updated.RowsAffected != 1 {
			t.Fatal("无法推进异步测试时钟")
		}
		runQueuedStep(t, t.Context(), pool)
		runQueuedStep(t, t.Context(), pool)
	}
	result := finishCacheRun(t, t.Context(), routes, pool, path+"/runs", run.ID)
	assertCacheRun(t, result, []bool{false, false}, "private-result-fixture", true)
	if remote.submits != 3 || remote.polls != 4 {
		t.Fatal("异步步骤接管后重复提交或遗漏原编号")
	}
}

// TestWorkflowFieldPreflight 失效引用要在访问数据集前定位到消费节点，且不阻止上游局部运行。
func TestWorkflowFieldPreflight(t *testing.T) {
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	routes, pool := workflowFixture(t, db, newEpisodeStorage(t))
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph.Nodes = append(flow.Graph.Nodes, workflow.Node{
		ID:  "consumer",
		Ref: flow.Graph.Nodes[0].Ref,
		Bindings: map[string]worknode.InputBinding{
			"greeting": {Source: "upstream", NodeID: "greet", Field: "removed_field"},
		},
	})
	flow.Graph.Edges = []workflow.Edge{
		{From: "input", To: "greet"},
		{From: "greet", To: "consumer"},
		{From: "consumer", To: "output"},
	}
	flow = updateCacheGraph(t, routes, flow)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := workflow.RunRequest{Revision: flow.Revision, DatasetID: "missing_dataset"}
	for _, mode := range []string{workflow.ModeAll, workflow.ModeThrough, workflow.ModeNode} {
		input.Mode = mode
		if mode != workflow.ModeAll {
			input.TargetNodeID = "consumer"
		}
		response := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, mode, testDatasetJSON(t, input))
		problem := workflowResponse[domain.Error](t, response, http.StatusUnprocessableEntity)
		if problem.Code != "INVALID_GRAPH" || problem.NodeID != "consumer" || !strings.Contains(problem.Message, "removed_field") {
			t.Fatal("预检应在读取录制前定位消费节点及失效字段")
		}
	}
	requireIdleQueue(t, t.Context(), pool)
	assertWorkflowTaskCount(t, db, 0)
	input.Mode = workflow.ModeThrough
	input.TargetNodeID = "greet"
	input.DatasetID = workflowRecording(t, db, routes)
	response := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "prefix", testDatasetJSON(t, input))
	accepted := workflowResponse[workflow.RunView](t, response, http.StatusAccepted)
	result := finishCacheRun(t, t.Context(), routes, pool, path, accepted.ID)
	assertCacheRun(t, result, []bool{false, false}, "Hello, 1!", false)
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "still-private", helloTask, robot, false), http.StatusForbidden)
}
