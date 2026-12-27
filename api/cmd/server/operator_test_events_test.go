// 本文件验证本地算子独立测试、日志权限以及工作流产物传递。
package main_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/execution"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/helloworld"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestLocalOperatorLifecycle 验证无需模型配置也能测试算子、串联执行并保留每步报告。
func TestLocalOperatorLifecycle(t *testing.T) {
	f := newExecutionFixtureWithConnection(t, nil, false, helloworld.NewExecutor())
	path := "/internal/admin/operators/hello_world/versions/v1/runs"
	body := testExecutionJSON(map[string]any{
		"dataset_id":           f.input.ID,
		"result_connection_id": testResultRoot.ConnectionID,
		"parameters":           map[string]string{"message": "隔离报告"},
	})
	requireStatus(t, call(f.routes, http.MethodPost, path, consoleToken, consoleOrigin, "member", body), http.StatusForbidden)
	queued := decodeExecution(t, keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "local-test", body), http.StatusAccepted)
	assertTestEventCodes(t, queued, execution.EventAccepted)
	read := path + "/" + queued.ID
	requireStatus(t, call(f.routes, http.MethodGet, read, consoleToken, "", "", ""), http.StatusForbidden)
	// 平台只有一个管理员；直接核对仓储的发起者过滤，无需创建第二个管理员。
	other := auth.Identity{Subject: "other-account", WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession}
	selection := execution.Selection{Kind: execution.TestKind, ID: helloworld.ID, Version: helloworld.Version}
	_, _, _, err := f.repo.Get(t.Context(), other, selection, queued.ID)
	var problem *domain.Error
	if !errors.As(err, &problem) || problem.Code != "NOT_FOUND" {
		t.Fatal("回执不得向其他账号返回", err)
	}
	requireStatus(t, accountCall(f.routes, http.MethodGet, "/internal/admin"+f.operatorPath()+"/"+queued.ID, f.admin, "", ""), http.StatusNotFound)
	f.process(t)
	completed := decodeExecution(t, accountCall(f.routes, http.MethodGet, read, f.admin, "", ""), http.StatusOK)
	if completed.Status != execution.Succeeded || completed.Output == nil || completed.Output.EpisodeCount != 2 {
		t.Fatalf("本地算子独立测试应产出完整数据集：%+v", completed.Failure)
	}
	assertTestEventCodes(t, completed, execution.EventAccepted, execution.EventClaimed, execution.EventCheckingAccess,
		execution.EventReadingInput, execution.EventExecuting, execution.EventSavingOutput, execution.EventVerifyingOutput,
		execution.EventCompletingTest, execution.EventSucceeded)
	if _, err := f.datasets.Dataset(t.Context(), domain.WorkspaceID, completed.Output.DatasetID); err == nil {
		t.Fatal("测试产物不得出现在共享数据集目录")
	}
	assertHelloWorkflow(t, f)

	f.saveModelConnection(t, "first-test-key")
	f.saveModelConnection(t, "rotated-test-key")
	_, available, err := store.NewOperatorVerificationRepository(f.provider).State(t.Context(), domain.WorkspaceID, helloworld.ID, helloworld.Version, operator.NoDependency)
	if err != nil || !available {
		t.Fatal("模型连接轮换不能禁用本地算子", err)
	}
	f.storage.failWrite.Store(true)
	failed := decodeExecution(t, keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "write-fails", body), http.StatusAccepted)
	f.process(t)
	result := decodeExecution(t, accountCall(f.routes, http.MethodGet, path+"/"+failed.ID, f.admin, "", ""), http.StatusOK)
	assertExecutionFailure(t, result, "STORAGE_UNAVAILABLE")
	assertTestEventCodes(t, result, execution.EventAccepted, execution.EventClaimed, execution.EventCheckingAccess,
		execution.EventReadingInput, execution.EventExecuting, execution.EventSavingOutput, execution.EventFailed)
}

// assertHelloWorkflow 用两个节点验证相同算子产物可串联，且保留原始视频和轨迹。
func assertHelloWorkflow(t *testing.T, f *executionFixture) {
	t.Helper()
	id := f.publishExecutionGraph(t, workflow.Graph{
		Nodes: []workflow.Node{
			{ID: "source", OperatorID: operator.Read, Version: operator.DatasetNodeVersion},
			{ID: "first", OperatorID: helloworld.ID, Version: helloworld.Version},
			{ID: "second", OperatorID: helloworld.ID, Version: helloworld.Version},
		},
		Edges: []workflow.Edge{{From: "source.output", To: "first.input"}, {From: "first.output", To: "second.input"}},
	})
	path := "/internal/workflows/" + id + "/runs"
	body := testExecutionJSON(map[string]any{
		"workflow_version":     1,
		"dataset_id":           f.input.ID,
		"result_connection_id": testResultRoot.ConnectionID,
	})
	queued := decodeExecution(t, call(f.routes, http.MethodPost, path, consoleToken, consoleOrigin, "local-workflow", body), http.StatusAccepted)
	f.process(t)
	result := decodeExecution(t, call(f.routes, http.MethodGet, path+"/"+queued.ID, consoleToken, "", "", ""), http.StatusOK)
	if result.Status != execution.Succeeded || result.Output == nil || len(result.Events) != 0 {
		t.Fatalf("本地链应成功且正式回执不暴露测试日志：%+v", result.Failure)
	}
	output, err := f.datasets.Dataset(t.Context(), domain.WorkspaceID, result.Output.DatasetID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"hello-world-000001.v1.json", "hello-world-000002.v1.json"} {
		if raw := f.storage.result.bodies[output.Location.Prefix+"pilas/reports/"+name]; !strings.Contains(string(raw), "Hello, world!") {
			t.Fatalf("缺少节点报告 %s", name)
		}
	}
	for key, source := range f.storage.source.bodies {
		name := strings.TrimPrefix(key, f.input.Location.Prefix)
		if string(f.storage.result.bodies[output.Location.Prefix+name]) != string(source) {
			t.Fatal("本地报告不得改动原始录制文件")
		}
	}
}

// TestExpiredWorkerCannotAppendTestEvent 验证新租约接手后，旧 worker 无法污染时间线。
func TestExpiredWorkerCannotAppendTestEvent(t *testing.T) {
	f := newExecutionFixture(t)
	path := "/internal/admin" + f.operatorPath()
	queued := decodeExecution(t, keyedConsolePost(f.routes, path, f.admin, consoleOrigin, "lease-test", f.testBody()), http.StatusAccepted)
	ctx := t.Context()
	claimed, err := f.repo.Claim(ctx, time.Minute)
	if err != nil || claimed == nil || claimed.ID != queued.ID {
		t.Fatal("未领取待执行测试", err)
	}
	err = f.db.WithContext(ctx).Model(&entity.ExecutionRun{}).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, queued.ID).
		Update("lease_until", time.Now().Add(-time.Minute)).Error
	if err != nil {
		t.Fatal(err)
	}
	f.process(t)
	err = f.repo.AppendTestEvent(ctx, *claimed, execution.TestEvent{Code: execution.EventExecuting})
	if !errors.Is(err, execution.ErrLeaseLost) {
		t.Fatal("旧租约不得追加阶段日志", err)
	}
	result := decodeExecution(t, accountCall(f.routes, http.MethodGet, path+"/"+queued.ID, f.admin, "", ""), http.StatusOK)
	assertTestEventCodes(t, result, execution.EventAccepted, execution.EventClaimed, execution.EventReclaimed,
		execution.EventCheckingAccess, execution.EventReadingInput, execution.EventExecuting, execution.EventModelDispatch,
		execution.EventSavingOutput, execution.EventVerifyingOutput, execution.EventCompletingTest, execution.EventSucceeded)
}

// assertTestEventCodes 核对回执按序包含全部已进入的阶段，没有混入失效租约事件。
func assertTestEventCodes(t *testing.T, run execution.View, expected ...execution.TestEventCode) {
	t.Helper()
	if len(run.Events) != len(expected) {
		t.Fatalf("事件数应为 %d，实际为 %+v", len(expected), run.Events)
	}
	for i, code := range expected {
		event := run.Events[i]
		if event.Sequence != i+1 || event.Code != code || event.At.IsZero() {
			t.Fatalf("第 %d 条事件应为 %s，实际为 %+v", i+1, code, event)
		}
	}
}
