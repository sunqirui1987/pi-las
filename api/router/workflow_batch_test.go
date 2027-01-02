// 本文件验证不同 Episode 的执行检查点、失败续跑和原发起人边界。
package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// batchOperator 支持在首条或第二条任务注入明确业务失败。
type batchOperator struct {
	// episodeProjection 复用只接受单条编号的输入契约。
	episodeProjection
	calls     [2]atomic.Int32
	failFirst atomic.Bool
}

// Submit 记录每条调用次数，复测时能检测错误的跨条重算。
func (f *batchOperator) Submit(_ context.Context, call operator.TaskCall) (operator.Submission, error) {
	var value struct {
		Index int `json:"episode_index"`
	}
	if err := json.Unmarshal(call.Input, &value); err != nil {
		return operator.Submission{}, err
	}
	count := f.calls[value.Index].Add(1)
	if value.Index == 0 && f.failFirst.Load() {
		return operator.Submission{}, domain.Problem("INVALID_INPUT", "data", "模拟首条失败")
	}
	if value.Index == 1 && count == 1 {
		return operator.Submission{}, domain.Problem("INVALID_INPUT", "data", "模拟第二条失败")
	}
	return operator.Submission{Output: call.Input}, nil
}

// TestBatchResume 不同运行记录不可串用，续跑原样沿用第一条结果，只有第二条再次调用。
func TestBatchResume(t *testing.T) {
	db := newMemberTestDatabase(t)
	impl := &batchOperator{}
	example := json.RawMessage(`{"episode_index":0}`)
	task := operator.Registration{
		Definition: operator.TaskDefinition{
			Workflow: &operator.WorkflowSchema{
				Version: 1,
				Templates: []operator.WorkflowTemplate{{
					ID:   "run",
					Name: "逐条执行",
					Inputs: []operator.Field{{
						Type:     "object",
						Label:    "输入",
						Source:   "episode",
						Required: true,
					}},
					Outputs: []operator.Field{{Type: "object", Label: "结果"}},
				}},
			},
			TaskSummary: operator.TaskSummary{ID: "batch_projection", Name: "批次投影"},
			TaskInput: operator.TaskInput{
				InputType: "object",
				Parameters: []operator.Parameter{
					{
						Name:        "episode_index",
						Type:        "number",
						Required:    true,
						Description: "录制索引。",
					},
				},
			},
			ExamplePair: operator.ExamplePair{
				ExampleInput:  example,
				ExampleOutput: example,
			},
		},
		Implementation: impl,
	}
	routes, pool := assembleTaskRoutes(t, db, newEpisodeStorage(t), task)
	change := workflow.Change{
		Name: "断点检查",
		Graph: graph.Canvas{
			Nodes: []graph.Node{{ID: "check", Ref: worknode.Ref{ID: "system:batch_projection", Version: 1}}},
			Edges: []graph.Edge{{From: "input", To: "check"}, {From: "check", To: "output"}},
		},
	}
	flow := workflowResponse[workflow.Detail](t, call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change)), http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes), Parallelism: 2}
	// execute 只通过正式控制台路由受理和读取，工作进程使用真实数据库租约。
	execute := func(key string) flowrun.View {
		t.Helper()
		response := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, key, testDatasetJSON(t, input))
		run := workflowResponse[flowrun.View](t, response, http.StatusAccepted)
		return finishCacheRun(t, t.Context(), routes, pool, path, run.ID)
	}
	first := execute("batch-1")
	if first.Status != "FAILED" || first.ResultID != "" || first.Steps[0].Status != "COMPLETED" {
		t.Fatal("未正确保留第一条检查点")
	}
	input.ResumeID = first.ID
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(testDatasetJSON(t, input)))
	request.Header.Set("Authorization", "Bearer "+workflowOtherMember(t, db))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", consoleOrigin)
	request.Header.Set("Idempotency-Key", "other-resume")
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	requireStatus(t, response, http.StatusNotFound)
	second := execute("batch-2")
	if second.Status != "COMPLETED" || second.ResultID == "" || !second.Steps[0].Reused || impl.calls[0].Load() != 1 || impl.calls[1].Load() != 2 {
		t.Fatal("续跑未按原检查点执行")
	}
	// 后继即使已经完成，旧失败回执也不允许使用另一个幂等键重复计算。
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "duplicate-successor", testDatasetJSON(t, input)), http.StatusConflict)
	input.ResumeID = second.ID
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "batch-3", testDatasetJSON(t, input)), http.StatusConflict)
	input.ResumeID = first.ID
	input.Parallelism = 5
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "batch-4", testDatasetJSON(t, input)), http.StatusBadRequest)

	// 单执行器会先结算首条算子。父运行再次取得租约时必须先读失败回执，不能补发第二条。
	impl.failFirst.Store(true)
	input.ResumeID = ""
	input.Parallelism = 2
	stopped := execute("batch-fail-first")
	if stopped.Status != "FAILED" || stopped.Steps[1].Status != "PENDING" || impl.calls[1].Load() != 2 {
		t.Fatal("已有失败回执后继续派发了下一条")
	}
}
