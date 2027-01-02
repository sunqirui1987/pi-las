// 本文件使用真实路由和 PostgreSQL 验证共享队列和固定并发；外部依赖均用显式替身。
package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const blockingTask = "blocking_fixture"

// queueGate 暂停在途操作，直到测试释放或 worker 收到取消。
type queueGate struct {
	entered chan string
	release chan struct{}
}

// wait 登记已经进入执行段的任务，再等待释放信号。
func (g *queueGate) wait(ctx context.Context, job string) error {
	select {
	case g.entered <- job:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// blockingOperator 模拟可受控暂停的同步本地算子，不使用模型或网络。
type blockingOperator struct {
	gate *queueGate
}

// ValidateInput 接受用于区分测试任务的非空字符串。
func (*blockingOperator) ValidateInput(input json.RawMessage) error {
	var value string
	if err := json.Unmarshal(input, &value); err != nil || value == "" {
		return errors.New("测试算子需要非空字符串")
	}
	return nil
}

// Submit 暂停本地任务，释放后回传该任务输入供回执校验。
func (o *blockingOperator) Submit(ctx context.Context, call operator.TaskCall) (operator.Submission, error) {
	if err := o.gate.wait(ctx, string(call.Input)); err != nil {
		return operator.Submission{}, err
	}
	return operator.Submission{Output: call.Input}, nil
}

// Poll 拒绝同步替身不应收到的上游查询。
func (*blockingOperator) Poll(context.Context, operator.PollCall) (operator.PollResult, error) {
	return operator.PollResult{}, errors.New("测试算子没有上游任务")
}

// blockingRecording 复用存储夹具，在运行发布前的首次录制复核时占用一个 worker。
type blockingRecording struct {
	// Storage 保留目录登记、对象读取和录制修订校验的原测试行为。
	dataset.Storage
	// ResultWriter 让运行完成后通过同一存储核验云端清单。
	dataset.ResultWriter
	gate  *queueGate
	armed atomic.Bool
}

// List 只在工作流已受理且测试已启用暂停点后阻塞一次。
func (s *blockingRecording) List(ctx context.Context, workspace string, location storage.Location, cursor string) ([]storage.Object, string, error) {
	if s.armed.CompareAndSwap(true, false) {
		if err := s.gate.wait(ctx, "workflow"); err != nil {
			return nil, "", err
		}
	}
	return s.Storage.List(ctx, workspace, location, cursor)
}

// startQueueWorkers 运行真实的后台池，失败和正常路径均在数据库清理前等待退出。
func startQueueWorkers(t *testing.T, pool *taskqueue.Pool, logs *bytes.Buffer) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(logging.WithLogger(t.Context(), logging.New(logs)))
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Serve(ctx)
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			t.Error("取消后共享任务池没有退出")
		}
	}
	t.Cleanup(stop)
	return stop
}

// waitQueueReceipt 通过只读回执轮询等待任务结束，提前报告确定的失败。
func waitQueueReceipt(t *testing.T, fetch func() string) {
	t.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	retry := time.NewTicker(20 * time.Millisecond)
	defer retry.Stop()
	for {
		status := fetch()
		switch status {
		case "COMPLETED":
			return
		case "PENDING", "RUNNING":
		default:
			t.Fatalf("队列任务未成功：%s", status)
		}
		select {
		case <-deadline.C:
			t.Fatalf("等待队列任务超时，当前状态 %s", status)
		case <-retry.C:
		}
	}
}

// queueOperatorStatus 通过发起成员的真实 Poll 读取任务状态。
func queueOperatorStatus(t *testing.T, routes http.Handler, operatorID, taskID string) string {
	t.Helper()
	response := pollOperator(routes, memberOperators, consoleToken, operatorID, taskID)
	return workflowResponse[operatortask.TaskReceipt](t, response, http.StatusOK).Metadata.Status
}

// TestSharedQueueConcurrency 验证七个算子和一个工作流共用八个名额，第九项不会提前运行。
func TestSharedQueueConcurrency(t *testing.T) {
	db := newMemberTestDatabase(t)
	gate := &queueGate{entered: make(chan string, 16), release: make(chan struct{})}
	bucket := newManagedBucket(newEpisodeStorage(t))
	objects := &blockingRecording{
		Storage:      bucket,
		ResultWriter: bucket,
		gate:         gate,
	}
	registration := operator.Registration{
		Definition: operator.TaskDefinition{
			TaskSummary: operator.TaskSummary{ID: blockingTask, Name: "本地并发替身", Category: "测试"},
			TaskInput: operator.TaskInput{
				InputType: "string",
			},
			ExamplePair: operator.ExamplePair{
				ExampleInput:  json.RawMessage(`"fixture"`),
				ExampleOutput: json.RawMessage(`"fixture"`),
			},
		},
		Implementation: &blockingOperator{gate: gate},
	}
	routes, pool := workflowPoolFixture(t, db, objects, 8, registration)
	change := workflow.Change{
		Name:  "共享队列输出夹具",
		Graph: graph.Canvas{Edges: []graph.Edge{{From: "input", To: "output"}}},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	path := consoleWorkflows + "/" + flow.ID + "/runs"
	accepted := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "mixed-run", testDatasetJSON(t, input))
	run := workflowResponse[flowrun.View](t, accepted, http.StatusAccepted)
	var operatorIDs []string
	for index := range 7 {
		key := fmt.Sprintf("job-%d", index)
		receipt := submitOperator(routes, memberOperators, consoleToken, key, blockingTask, testDatasetJSON(t, key), false)
		operatorIDs = append(operatorIDs, taskReceipt(t, receipt, http.StatusAccepted, "PENDING").Metadata.ID)
	}
	objects.armed.Store(true)
	var logs bytes.Buffer
	stop := startQueueWorkers(t, pool, &logs)
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	entered := make(map[string]bool, 8)
	for range 8 {
		select {
		case job := <-gate.entered:
			if entered[job] {
				t.Fatalf("同一任务重复进入执行段：%s", job)
			}
			entered[job] = true
		case <-deadline.C:
			t.Fatalf("八个混合任务未能同时运行，已进入 %d 个", len(entered))
		}
	}
	if !entered["workflow"] {
		t.Fatal("工作流没有使用共享执行名额")
	}
	ninth := submitOperator(routes, memberOperators, consoleToken, "overflow", greetingTask, robot, false)
	ninthID := taskReceipt(t, ninth, http.StatusAccepted, "PENDING").Metadata.ID
	// 等待超过一次空队列查询间隔，确认没有额外 worker 领取第九项。
	window := time.NewTimer(650 * time.Millisecond)
	defer window.Stop()
	select {
	case job := <-gate.entered:
		t.Fatalf("占满后仍有任务进入执行段：%s", job)
	case <-window.C:
	}
	if status := queueOperatorStatus(t, routes, greetingTask, ninthID); status != "PENDING" {
		t.Fatalf("释放名额前第九项应保持排队，实际 %s", status)
	}
	close(gate.release)
	for _, id := range operatorIDs {
		waitQueueReceipt(t, func() string { return queueOperatorStatus(t, routes, blockingTask, id) })
	}
	waitQueueReceipt(t, func() string { return queueOperatorStatus(t, routes, greetingTask, ninthID) })
	waitQueueReceipt(t, func() string {
		return workflowResponse[flowrun.View](t, call(routes, http.MethodGet, path+"/"+run.ID, consoleToken, "", "", ""), http.StatusOK).Status
	})
	stop()
	logText := logs.String()
	if strings.Count(logText, "operator.claimed") != 8 || strings.Count(logText, "workflow.completed") != 1 {
		t.Fatal("共享队列未记录每次算子领取和工作流完成")
	}
	for _, event := range []string{"task_queue.started", "task_queue.stopped", `"concurrency":8`, `"worker":8`, run.ID, ninthID} {
		if !strings.Contains(logText, event) {
			t.Fatalf("后台日志缺少并发、执行者或任务关联：%s", event)
		}
	}
}

// TestSharedQueueSingleWorker 验证空闲池能领取新提交的任务，父流程不会占着唯一执行名额等子任务。
func TestSharedQueueSingleWorker(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, pool := workflowPoolFixture(t, db, newEpisodeStorage(t), 1)
	flow := saveFixtureWorkflow(t, routes)
	flowID := flow.ID
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	path := consoleWorkflows + "/" + flowID + "/runs"
	var logs bytes.Buffer
	stop := startQueueWorkers(t, pool, &logs)
	accepted := call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "single-run", testDatasetJSON(t, input))
	run := workflowResponse[flowrun.View](t, accepted, http.StatusAccepted)
	acceptedTask := submitOperator(routes, memberOperators, consoleToken, "single-op", greetingTask, robot, false)
	taskID := taskReceipt(t, acceptedTask, http.StatusAccepted, "PENDING").Metadata.ID
	waitQueueReceipt(t, func() string { return queueOperatorStatus(t, routes, greetingTask, taskID) })
	waitQueueReceipt(t, func() string {
		current := workflowResponse[flowrun.View](t, call(routes, http.MethodGet, path+"/"+run.ID, consoleToken, "", "", ""), http.StatusOK)
		if current.Status == "COMPLETED" && current.ResultID == "" {
			t.Fatal("工作流成功时必须已发布结果数据集")
		}
		return current.Status
	})
	stop()
	var tasks []entity.OperatorTask
	err := db.WithContext(t.Context()).Where("workspace_id = ? AND purpose = ?", domain.WorkspaceID, operatortask.WorkflowTask).Find(&tasks).Error
	if err != nil || len(tasks) != 2 {
		t.Fatalf("两个 Episode 应各有一条子任务，实际 %d：%v", len(tasks), err)
	}
	for _, task := range tasks {
		if task.Status != "COMPLETED" {
			t.Fatalf("子任务没有由同一 worker 完成：%s", task.Status)
		}
	}
	logText := logs.String()
	if !strings.Contains(logText, `"concurrency":1`) || strings.Count(logText, "operator.claimed") != 3 {
		t.Fatal("独立算子和两个子任务应各被单 worker 领取一次")
	}
}
