// 本文件以真实路由、PostgreSQL 和显式远端替身验证独立算子。
package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/taskqueue"
	"github.com/sunqirui1987/pi-las/api/store"
	"gorm.io/gorm"
)

const (
	clientOperators = "/v1/operators"
	memberOperators = "/internal/operators"
	remoteTask      = "remote_fixture"
	robot           = "\"Robo\""
)

// submitOperator 通过统一包络发送该版本的原始 JSON。
func submitOperator(routes http.Handler, endpoint, token, key, id, data string, confirm bool) *httptest.ResponseRecorder {
	body := operatortask.TaskSubmit{
		TaskRef:         operatortask.TaskRef{OperatorID: id},
		Data:            json.RawMessage(data),
		ConfirmExternal: confirm,
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return call(routes, http.MethodPost, endpoint+"/submit", token, consoleOrigin, key, string(encoded))
}

// pollOperator 以原身份和用途读取指定版本回执。
func pollOperator(routes http.Handler, endpoint, token, id, task string) *httptest.ResponseRecorder {
	body, err := json.Marshal(operatortask.TaskPoll{
		TaskRef: operatortask.TaskRef{OperatorID: id},
		ID:      task,
	})
	if err != nil {
		panic(err)
	}
	return call(routes, http.MethodPost, endpoint+"/poll", token, consoleOrigin, "", string(body))
}

// taskReceipt 检查 HTTP 状态、任务状态和禁止缓存的边界。
func taskReceipt(t *testing.T, response *httptest.ResponseRecorder, status int, taskStatus string) operatortask.TaskReceipt {
	t.Helper()
	requireStatus(t, response, status)
	var result operatortask.TaskReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Metadata.ID == "" || result.Metadata.Status != taskStatus || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("回执不符合 %s：%v", taskStatus, err)
	}
	return result
}

// runQueuedStep 通过共享队列推进一次，可用重建后的池模拟接管。
func runQueuedStep(t *testing.T, ctx context.Context, pool *taskqueue.Pool) {
	t.Helper()
	// 入队时间来自网关，就绪判断来自 PostgreSQL。只在尚未领取时短暂等待，
	// 上限小于工作流下一次轮询间隔，防止误推进延迟任务。
	deadline := time.Now().Add(100 * time.Millisecond)
	for {
		processed, err := pool.ProcessOne(ctx)
		if err != nil {
			t.Fatalf("领取任务失败：%v", err)
		}
		if processed {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("等待队列任务就绪超时")
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// requireIdleQueue 验证终态或暂缓任务没有被再次领取。
func requireIdleQueue(t *testing.T, ctx context.Context, pool *taskqueue.Pool) {
	t.Helper()
	if processed, err := pool.ProcessOne(ctx); err != nil || processed {
		t.Fatalf("队列不该还有可运行任务：%v", err)
	}
}

// promoteFixtureActor 只在临时测试 schema 提升固定测试会话的角色。
func promoteFixtureActor(t *testing.T, db *gorm.DB) {
	t.Helper()
	result := db.WithContext(t.Context()).Model(&entity.User{}).Where("id = ?", "alpha").Update("role", account.PlatformAdmin)
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("无法设置测试管理员")
	}
}

// TestIndependentOperatorAccessAndReplay 验证默认路由鉴权、首次调用、幂等及隔离。
func TestIndependentOperatorAccessAndReplay(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, tasks := assembleTaskRoutes(t, db, nil)
	requireStatus(t, submitOperator(routes, clientOperators, "", "anonymous", greetingTask, robot, false), http.StatusUnauthorized)
	for _, path := range []string{"/v1/runs/old", "/internal/admin/operators/old/versions/v1/runs"} {
		requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusNotFound)
	}
	for _, action := range []string{"submit", "poll"} {
		requireStatus(t, call(routes, http.MethodPost, "/internal/admin/operators/"+action, consoleToken, consoleOrigin, "retired", "{}"), http.StatusNotFound)
	}
	requireStatus(t, submitOperator(routes, memberOperators, publicToken, "client-on-console", greetingTask, robot, false), http.StatusUnauthorized)
	requireStatus(t, submitOperator(routes, clientOperators, consoleToken, "console-on-client", greetingTask, robot, false), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, memberOperators+"/submit", consoleToken, "https://outside.example.test", "cross-origin", "{}"), http.StatusForbidden)
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "invalid-shape", greetingTask, "null", false), http.StatusBadRequest)
	// 客户 Key 首次调用前没有管理员操作，也没有先提交控制台任务。
	responses := parallelCalls(12, func(_ int) *httptest.ResponseRecorder {
		return submitOperator(routes, clientOperators, publicToken, "same-key", greetingTask, robot, false)
	})
	accepted := taskReceipt(t, responses[0], http.StatusAccepted, "PENDING")
	for _, response := range responses[1:] {
		requireStatus(t, response, http.StatusAccepted)
		if response.Body.String() != responses[0].Body.String() {
			t.Fatal("并发重放未返回原回执")
		}
	}
	requireStatus(t, submitOperator(routes, clientOperators, publicToken, "same-key", greetingTask, "\"other\"", false), http.StatusConflict)
	requireStatus(t, pollOperator(routes, memberOperators, consoleToken, greetingTask, accepted.Metadata.ID), http.StatusNotFound)
	requireStatus(t, pollOperator(routes, clientOperators, otherToken, greetingTask, accepted.Metadata.ID), http.StatusUnauthorized)
	taskReceipt(t, pollOperator(routes, clientOperators, publicToken, greetingTask, accepted.Metadata.ID), http.StatusOK, "PENDING")
	runQueuedStep(t, t.Context(), tasks)
	finished := taskReceipt(t, pollOperator(routes, clientOperators, publicToken, greetingTask, accepted.Metadata.ID), http.StatusOK, "COMPLETED")
	if string(finished.Data) != "[\"Hello, Robo!\"]" || finished.Metadata.EndedAt == nil {
		t.Fatal("字符串输入未返回该版本声明的数组输出")
	}
	var count int64
	err := db.WithContext(t.Context()).Model(&entity.OperatorTask{}).Where("workspace_id = ? AND purpose = ?", domain.WorkspaceID, operatortask.ClientTask).Count(&count).Error
	if err != nil || count != 1 {
		t.Fatal("并发同键请求排入了多个任务")
	}

	var logs bytes.Buffer
	logPoll := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := logging.WithLogger(r.Context(), logging.New(&logs))
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
	console := taskReceipt(t, submitOperator(routes, memberOperators, consoleToken, "console-run", greetingTask, robot, false), http.StatusAccepted, "PENDING")
	for _, query := range []struct {
		endpoint string
		token    string
		id       string
		status   string
	}{
		{memberOperators, consoleToken, console.Metadata.ID, "PENDING"},
		{clientOperators, publicToken, accepted.Metadata.ID, "COMPLETED"},
	} {
		response := pollOperator(logPoll, query.endpoint, query.token, greetingTask, query.id)
		taskReceipt(t, response, http.StatusOK, query.status)
		if !strings.HasPrefix(response.Header().Get(handler.RequestIDHeader), "req_") || logs.Len() != 0 {
			t.Fatalf("%s 成功查询应返回请求编号，且默认日志静默", query.endpoint)
		}
	}
	rejected := pollOperator(logPoll, memberOperators, consoleToken, greetingTask, accepted.Metadata.ID)
	requireStatus(t, rejected, http.StatusNotFound)
	var event map[string]any
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
		t.Fatalf("Poll 拒绝应只记一条结算日志：%v", err)
	}
	if event["msg"] != "http.request" || event["level"] != "WARN" || event["outcome"] != "rejected" ||
		event["request_id"] != rejected.Header().Get(handler.RequestIDHeader) {
		t.Fatal("Poll 拒绝应保留分类和关联编号")
	}
}

// resumableOperator 统计出站动作，模拟远端回执和暂时失败。
type resumableOperator struct {
	submits   int
	polls     int
	badOutput bool
}

// resumableDefinition 用 null 输入和字符串输出覆盖其他 JSON 类型。
func resumableDefinition() operator.TaskDefinition {
	return operator.TaskDefinition{
		Workflow: &operator.WorkflowSchema{
			Version: 1,
			Templates: []operator.WorkflowTemplate{{
				ID:   "run",
				Name: "逐条执行",
				Inputs: []operator.Field{{
					Type:     "null",
					Label:    "输入",
					Source:   "episode",
					Required: true,
				}},
				Outputs: []operator.Field{{Type: "string", Label: "结果"}},
			}},
		},
		TaskSummary:  operator.TaskSummary{ID: remoteTask, Name: "远端替身", Category: "测试"},
		ExternalData: "模拟外发",
		TaskInput: operator.TaskInput{
			InputType: "null",
		},
		ExamplePair: operator.ExamplePair{
			ExampleInput:  json.RawMessage("null"),
			ExampleOutput: json.RawMessage("\"fixture\""),
		},
	}
}

// ValidateInput 允许任意合法 JSON。
func (*resumableOperator) ValidateInput(json.RawMessage) error {
	return nil
}

// Submit 持久化检查点后模拟返回可恢复编号。
func (a *resumableOperator) Submit(ctx context.Context, call operator.TaskCall) (operator.Submission, error) {
	if err := call.BeforeDispatch(ctx); err != nil {
		return operator.Submission{}, err
	}
	a.submits++
	return operator.Submission{UpstreamID: "upstream_fixture_id"}, nil
}

// Poll 先模拟暂时失败，并拒绝任何替换编号。
func (a *resumableOperator) Poll(_ context.Context, call operator.PollCall) (operator.PollResult, error) {
	a.polls++
	if call.UpstreamID != "upstream_fixture_id" {
		return operator.PollResult{}, errors.New("测试收到不匹配的上游编号")
	}
	if a.polls == 1 {
		return operator.PollResult{}, operator.ErrPollRetry
	}
	if a.badOutput {
		return operator.PollResult{Output: json.RawMessage("{")}, nil
	}
	return operator.PollResult{Output: json.RawMessage("\"private-result-fixture\"")}, nil
}

// expireTaskClock 在临时测试 schema 推进领取时钟，避免阻塞等候租期。
func expireTaskClock(t *testing.T, db *gorm.DB, id, field string) {
	t.Helper()
	result := db.WithContext(t.Context()).Model(&entity.OperatorTask{}).
		Where("workspace_id = ? AND id = ?", domain.WorkspaceID, id).Update(field, time.Now().Add(-time.Second))
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("无法移动测试任务时钟")
	}
}

// TestIndependentOperatorRecovery 覆盖只续查、未知不重发、事务回滚和结果校验。
func TestIndependentOperatorRecovery(t *testing.T) {
	db := newMemberTestDatabase(t)
	remote := &resumableOperator{}
	registration := operator.Registration{Definition: resumableDefinition(), Implementation: remote}
	routes, tasks := assembleTaskRoutes(t, db, nil, registration)
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "no-confirm", remoteTask, "null", false), http.StatusBadRequest)
	// 测试实现刻意接受任意 JSON，平台仍须执行注册的 null 契约。
	requireStatus(t, submitOperator(routes, memberOperators, consoleToken, "wrong-type", remoteTask, `{}`, true), http.StatusBadRequest)
	requireIdleQueue(t, t.Context(), tasks)
	// create 通过普通成员入口登记带外发声明的替身任务。
	create := func(key string) string {
		t.Helper()
		return taskReceipt(t, submitOperator(routes, memberOperators, consoleToken, key, remoteTask, "null", true), http.StatusAccepted, "PENDING").Metadata.ID
	}
	pending := create("recoverable")
	var logs bytes.Buffer
	ctx := logging.WithLogger(t.Context(), slog.New(slog.NewJSONHandler(&logs, nil)))
	runQueuedStep(t, ctx, tasks)
	if remote.submits != 1 || remote.polls != 0 {
		t.Fatal("一次领取应只执行一次上游提交")
	}
	local := taskReceipt(t, submitOperator(routes, memberOperators, consoleToken, "other-queued", greetingTask, robot, false), http.StatusAccepted, "PENDING")
	runQueuedStep(t, ctx, tasks)
	taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, greetingTask, local.Metadata.ID), http.StatusOK, "COMPLETED")
	_, restarted := assembleTaskRoutes(t, db, nil, registration)
	expireTaskClock(t, db, pending, "next_poll_at")
	runQueuedStep(t, ctx, restarted)
	taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, remoteTask, pending), http.StatusOK, "RUNNING")
	expireTaskClock(t, db, pending, "next_poll_at")
	runQueuedStep(t, ctx, restarted)
	result := taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, remoteTask, pending), http.StatusOK, "COMPLETED")
	if remote.submits != 1 || remote.polls != 2 || string(result.Data) != "\"private-result-fixture\"" {
		t.Fatal("接管后应只通过原编号查询结果")
	}
	for _, client := range []struct {
		endpoint string
		token    string
	}{
		{memberOperators, consoleToken},
		{clientOperators, publicToken},
	} {
		invalid := submitOperator(routes, client.endpoint, client.token, "wrong-type", remoteTask, `false`, false)
		requireStatus(t, invalid, http.StatusBadRequest)
	}
	requireIdleQueue(t, t.Context(), restarted)
	for _, name := range []string{"operator.claimed", "operator.dispatch_recorded", "operator.poll_retry", "operator.completed", pending} {
		if !strings.Contains(logs.String(), name) {
			t.Fatalf("缺少执行关联或阶段日志：%s", name)
		}
	}
	if strings.Count(logs.String(), "operator.poll_scheduled") != 1 || strings.Contains(logs.String(), `"resume_upstream":true`) {
		t.Fatal("默认日志只记录首次保存上游编号，例行续查不能刷屏")
	}
	for _, private := range []string{"upstream_fixture_id", "private-result-fixture", consoleToken, publicToken} {
		if strings.Contains(logs.String(), private) {
			t.Fatal("日志包含样本、凭证或上游编号")
		}
	}

	uncertain := create("uncertain")
	expireTaskClock(t, db, uncertain, "next_poll_at")
	database := store.NewDatabase(db)
	repository := store.NewOperatorTaskRepository(database)
	work, err := store.NewTaskQueueRepository(database).Claim(t.Context(), domain.WorkspaceID)
	claimed := work.Operator
	if err != nil || claimed == nil || claimed.ID != uncertain {
		t.Fatalf("未领取到指定任务：%v", err)
	}
	if err := repository.MarkTaskDispatch(t.Context(), *claimed, nil); err != nil {
		t.Fatal(err)
	}
	claimed.Status = "COMPLETED"
	claimed.Output = json.RawMessage("null")
	if err := repository.Settle(t.Context(), *claimed, failAccessCheck); err == nil {
		t.Fatal("结算副作用失败未回滚")
	}
	taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, remoteTask, uncertain), http.StatusOK, "RUNNING")
	expireTaskClock(t, db, uncertain, "lease_until")
	runQueuedStep(t, ctx, restarted)
	failure := taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, remoteTask, uncertain), http.StatusOK, "FAILED")
	if remote.submits != 1 || remote.polls != 2 || failure.Metadata.Code != "MODEL_RESULT_UNKNOWN" || failure.Data != nil {
		t.Fatal("已经派发且没有编号的任务不得重发")
	}

	invalid := create("invalid-output")
	remote.badOutput = true
	runQueuedStep(t, ctx, restarted)
	expireTaskClock(t, db, invalid, "next_poll_at")
	runQueuedStep(t, ctx, restarted)
	result = taskReceipt(t, pollOperator(routes, memberOperators, consoleToken, remoteTask, invalid), http.StatusOK, "FAILED")
	if result.Metadata.Code != "OPERATOR_OUTPUT_INVALID" || result.Data != nil {
		t.Fatal("不符合 Schema 的结果不能存为成功")
	}
}

// failAccessCheck 模拟结算时权限复核失败，检查任务终态会回滚。
func failAccessCheck(context.Context) error {
	return errors.New("模拟事务失败")
}

// drainingOperator 在派发检查点两侧触发网关退出，核对请求仍受原截止时间限制。
type drainingOperator struct {
	resumableOperator
	stop   context.CancelFunc
	before bool
}

// Submit 仅在检查点成功后计入外发，随后返回同步结果。
func (a *drainingOperator) Submit(ctx context.Context, call operator.TaskCall) (operator.Submission, error) {
	if a.before {
		a.stop()
	}
	if err := call.BeforeDispatch(ctx); err != nil {
		return operator.Submission{}, err
	}
	a.submits++
	a.stop()
	if _, ok := ctx.Deadline(); !ok {
		return operator.Submission{}, context.DeadlineExceeded
	}
	return operator.Submission{Output: json.RawMessage(`"done"`)}, ctx.Err()
}

// TestOperatorShutdown 在真实队列与数据库上验证关停不会取消已派发的请求或放行新派发。
func TestOperatorShutdown(t *testing.T) {
	for _, before := range []bool{false, true} {
		db := newMemberTestDatabase(t)
		var logs bytes.Buffer
		ctx, cancel := context.WithCancel(logging.WithLogger(t.Context(), slog.New(slog.NewJSONHandler(&logs, nil))))
		remote := &drainingOperator{stop: cancel, before: before}
		routes, tasks := assembleTaskRoutes(t, db, nil, operator.Registration{
			Definition:     resumableDefinition(),
			Implementation: remote,
		})
		created := submitOperator(routes, memberOperators, consoleToken, "shutdown", remoteTask, "null", true)
		id := taskReceipt(t, created, http.StatusAccepted, "PENDING").Metadata.ID
		runQueuedStep(t, ctx, tasks)
		cancel()
		receipt := pollOperator(routes, memberOperators, consoleToken, remoteTask, id)
		if before {
			taskReceipt(t, receipt, http.StatusOK, "RUNNING")
			if remote.submits != 0 || strings.Contains(logs.String(), "operator.dispatch_recorded") {
				t.Fatal("关停后仍开始派发")
			}
			continue
		}
		taskReceipt(t, receipt, http.StatusOK, "COMPLETED")
		if remote.submits != 1 || !strings.Contains(logs.String(), "operator.completed") || !strings.Contains(logs.String(), id) {
			t.Fatal("已派发请求未按原任务结算")
		}
	}
}
