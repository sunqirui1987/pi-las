// 本文件通过真实路由和临时测试 schema 验证任务中心的合并与授权。
package router_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/taskcenter"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
)

// TestTaskCenterReceipts 核对混合分页、同一时间边界、私人回执和安全日志。
func TestTaskCenterReceipts(t *testing.T) {
	const path = "/internal/tasks"
	db := newMemberTestDatabase(t)
	other := workflowOtherMember(t, db)
	routes, pool := workflowFixture(t, db, newEpisodeStorage(t))
	flow := saveFixtureWorkflow(t, routes)
	taskReceipt(t, submitOperator(routes, memberOperators, consoleToken, "first-run", greetingTask, robot, false), http.StatusAccepted, "PENDING")
	runQueuedStep(t, t.Context(), pool)
	completed := workflowResponse[taskcenter.Page](t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusOK)
	if len(completed.Items) != 1 || completed.Items[0].Kind != "console" || completed.Items[0].Name != "本地问候夹具" {
		t.Fatal("成员应看到本人已完成的算子任务和名称")
	}
	completedID := completed.Items[0].ID
	userTask := taskReceipt(t, submitOperator(routes, memberOperators, consoleToken, "center-run", greetingTask, robot, false), http.StatusAccepted, "PENDING")
	clientTask := taskReceipt(t, submitOperator(routes, clientOperators, publicToken, "center-client", greetingTask, robot, false), http.StatusAccepted, "PENDING")
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	flowPath := consoleWorkflows + "/" + flow.ID + "/runs"
	queued := call(routes, http.MethodPost, flowPath, consoleToken, consoleOrigin, "center-workflow", testDatasetJSON(t, input))
	run := workflowResponse[flowrun.View](t, queued, http.StatusAccepted)
	for range 3 {
		runQueuedStep(t, t.Context(), pool)
	}
	// 结算父运行后才允许在列表删除，避免把已派发步骤当成已结束运行。
	for range 12 {
		status := workflowResponse[flowrun.View](t, call(routes, http.MethodGet, flowPath+"/"+run.ID, consoleToken, "", "", ""), http.StatusOK).Status
		if status == "COMPLETED" || status == "FAILED" {
			break
		}
		runQueuedStep(t, t.Context(), pool)
	}
	finished := call(routes, http.MethodGet, flowPath+"/"+run.ID, consoleToken, "", "", "")
	if details := workflowResponse[flowrun.View](t, finished, http.StatusOK); len(details.Steps) == 0 {
		t.Fatal("原工作流回执应可查看步骤")
	}
	// checkHistory 验证同一可见性同时控制目录状态和运行历史，直接回执仍可核验。
	checkHistory := func(hidden bool) {
		t.Helper()
		history := workflowResponse[struct{ Items []flowrun.View }](t, call(routes, "GET", flowPath, consoleToken, "", "", ""), 200)
		status := "COMPLETED"
		if hidden {
			status = ""
		}
		if hidden && len(history.Items) != 0 || !hidden && (len(history.Items) != 1 || history.Items[0].ID != run.ID) {
			t.Fatal("运行记录和任务中心可见性不一致")
		}
		requireDirectoryRunStatus(t, call(routes, "GET", consoleWorkflows, consoleToken, "", "", ""), flow.ID, status)
		detail := workflowResponse[flowrun.View](t, call(routes, "GET", flowPath+"/"+run.ID, consoleToken, "", "", ""), 200)
		if detail.Hidden != hidden || detail.ResultID == "" || len(detail.Steps) == 0 {
			t.Fatal("清理列表应保留可恢复的步骤和已发布结果")
		}
	}
	checkHistory(false)
	single := testDatasetJSON(t, taskcenter.HideRequest{ID: run.ID, Count: 1})
	batch := workflowResponse[taskcenter.Batch](t, call(routes, "POST", path+"/hide", consoleToken, consoleOrigin, "hide-one-run", single), 200)
	checkHistory(true)
	requireStatus(t, call(routes, "POST", path+"/restore", consoleToken, consoleOrigin, "restore-one-run", testDatasetJSON(t, batch)), 200)
	checkHistory(false)
	// 删除已完成运行的定义后，任务中心仍应从原快照读取名称及回执。
	requireStatus(t, call(routes, http.MethodDelete, consoleWorkflows+"/"+flow.ID, consoleToken, consoleOrigin, "", ""), http.StatusNoContent)
	requireStatus(t, call(routes, http.MethodGet, flowPath+"/"+run.ID, consoleToken, "", "", ""), http.StatusOK)
	var children []entity.OperatorTask
	if err := db.WithContext(t.Context()).Select("id").Where("workspace_id = ? AND purpose = ?", domain.WorkspaceID, "workflow").Find(&children).Error; err != nil || len(children) == 0 {
		t.Fatal("测试需要已创建的内部子算子")
	}
	memberTask := centerFixtureTask(domain.WorkspaceID, "beta", "console", domain.ID("task_"), run.StartedAt)
	memberClient := centerFixtureTask(domain.WorkspaceID, "beta", "client", domain.ID("task_"), run.StartedAt)
	foreignTask := centerFixtureTask("different-workspace", "alpha", "console", domain.ID("task_"), run.StartedAt)
	rows := []entity.OperatorTask{memberTask, memberClient, foreignTask}
	for i := range 20 {
		id := fmt.Sprintf("task_%032x", i+1)
		rows = append(rows, centerFixtureTask(domain.WorkspaceID, "alpha", "console", id, run.StartedAt))
	}
	if err := db.WithContext(t.Context()).Create(&rows).Error; err != nil {
		t.Fatal("无法准备跨时间边界和授权范围的测试任务")
	}
	var logs bytes.Buffer
	logger := logging.New(&logs)
	observed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	response := call(observed, http.MethodGet, path, consoleToken, "", "", "")
	first := workflowResponse[taskcenter.Page](t, response, http.StatusOK)
	if logs.Len() != 0 || response.Header().Get("Cache-Control") != "no-store" || response.Header().Get(handler.RequestIDHeader) == "" {
		t.Fatal("列表成功查询默认不刷日志，仍保留请求编号且禁止缓存")
	}
	if len(first.Items) != 20 || first.Next == "" || first.Items[0].ID != rows[len(rows)-1].ID {
		t.Fatal("任务列表应按时间及编号倒序，并携带下一页游标")
	}
	secondURL := path + "?" + url.Values{"cursor": {first.Next}}.Encode()
	secondResponse := call(observed, http.MethodGet, secondURL, consoleToken, "", "", "")
	second := workflowResponse[taskcenter.Page](t, secondResponse, http.StatusOK)
	if len(second.Items) != 3 || second.Next != "" || second.Items[0].ID != run.ID || second.Items[0].Name != flow.Name {
		t.Fatal("跨类游标不得遗漏同一发起时间的工作流，且要使用发布版本的名称")
	}
	seen := make(map[string]taskcenter.Summary)
	for _, item := range append(first.Items, second.Items...) {
		if _, exists := seen[item.ID]; exists {
			t.Fatal("同一回执出现在两页")
		}
		seen[item.ID] = item
	}
	if seen[run.ID].Steps == 0 || seen[run.ID].Steps != seen[run.ID].CompletedSteps {
		t.Fatal("工作流摘要必须包含已结算的真实步骤进度")
	}
	if seen[completedID].Status != "COMPLETED" || seen[userTask.Metadata.ID].Status != "COMPLETED" || seen[run.ID].ResourceID != flow.ID {
		t.Fatal("列表必须显示当前已保存的状态和原业务编号")
	}
	if seen[children[0].ID].ID != "" || seen[clientTask.Metadata.ID].ID != "" || seen[memberTask.ID].ID != "" || seen[foreignTask.ID].ID != "" {
		t.Fatal("客户、内部子算子、其他发起人和其他工作空间的回执不得进入列表")
	}
	for _, marker := range []string{"private-output", "private-upstream", "private-input", "lease_token", "snapshot", "Hello, Robo"} {
		if strings.Contains(response.Body.String(), marker) || strings.Contains(secondResponse.Body.String(), marker) {
			t.Fatal("列表不应包含业务载荷或检查点")
		}
	}
	memberResponse := accountCall(observed, http.MethodGet, path, other, "", "")
	member := workflowResponse[taskcenter.Page](t, memberResponse, http.StatusOK)
	if len(member.Items) != 1 || member.Items[0].ID != memberTask.ID {
		t.Fatal("成员不能读取客户入口的任务")
	}
	requireStatus(t, accountCall(routes, http.MethodGet, flowPath+"/"+run.ID, other, "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, path, publicToken, "", "", ""), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodGet, path, "", "", "", ""), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodGet, "/v1/tasks", publicToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "", ""), http.StatusMethodNotAllowed)

	// 工作流定义已删除，仍按发布名检索；仅隐藏本人列表，不影响原回执。
	search := path + "?query=" + url.QueryEscape(flow.Name)
	if items := workflowResponse[taskcenter.Page](t, call(routes, http.MethodGet, search, consoleToken, "", "", ""), http.StatusOK).Items; len(items) != 1 || items[0].ID != run.ID {
		t.Fatal("按已删除流程的发布名查询失败")
	}
	body := testDatasetJSON(t, taskcenter.HideRequest{Group: "all", Query: flow.Name, Count: 1})
	hidden := call(observed, http.MethodPost, path+"/hide", consoleToken, consoleOrigin, "hide-run", body)
	requireStatus(t, hidden, http.StatusOK)
	if !strings.Contains(logs.String(), "task_center.hide_receipt") || !strings.Contains(logs.String(), hidden.Header().Get(handler.RequestIDHeader)) || strings.Contains(logs.String(), flow.Name) {
		t.Fatal("隐藏日志应关联请求且不含检索内容")
	}
	logs.Reset()
	requireStatus(t, call(routes, http.MethodGet, flowPath+"/"+run.ID, consoleToken, "", "", ""), http.StatusOK)
	if items := workflowResponse[taskcenter.Page](t, call(routes, http.MethodGet, search, consoleToken, "", "", ""), http.StatusOK).Items; len(items) != 0 {
		t.Fatal("隐藏后仍出现在列表")
	}
	history := workflowResponse[struct{ Items []flowrun.View }](t, call(routes, "GET", flowPath, consoleToken, "", "", ""), 200)
	if len(history.Items) != 0 {
		t.Fatal("批量清空后工作流仍能看到运行记录")
	}
	bad := call(observed, http.MethodGet, path+"?cursor=private-log-cursor", consoleToken, "", "", "")
	requireStatus(t, bad, http.StatusBadRequest)
	if strings.Contains(logs.String(), "private-log-cursor") {
		t.Fatal("错误日志不能包含查询值")
	}
	var event map[string]any
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil || event["level"] != "WARN" || event["actor_id"] != "alpha" || event["request_id"] != bad.Header().Get(handler.RequestIDHeader) {
		t.Fatal("拒绝日志必须可按响应头和已认证的操作人定位")
	}
	logs.Reset()
	if err := db.WithContext(t.Context()).Migrator().RenameTable(&entity.OperatorTask{}, "task_center_unavailable"); err != nil {
		t.Fatal("无法在临时测试 schema 模拟查询失败")
	}
	failed := call(observed, http.MethodGet, path, consoleToken, "", "", "")
	requireStatus(t, failed, http.StatusInternalServerError)
	if !strings.Contains(logs.String(), "读取任务中心算子摘要") || !strings.Contains(logs.String(), "42P01") || !strings.Contains(logs.String(), failed.Header().Get(handler.RequestIDHeader)) {
		t.Fatal("数据库故障必须记录安全的操作名、原因和请求编号")
	}
}

// centerFixtureTask 直接准备固定时间和授权范围的已完成回执，并附上禁止进入摘要的标记。
func centerFixtureTask(workspace, subject, purpose, id string, at time.Time) entity.OperatorTask {
	return entity.OperatorTask{
		WorkspaceID: workspace,
		Subject:     subject,
		Purpose:     purpose,
		ID:          id,
		OperatorID:  greetingTask,
		Status:      "COMPLETED",
		SubmittedAt: at,
		Input:       []byte("private-input"),
		Output:      []byte("private-output"),
		UpstreamID:  "private-upstream",
	}
}

// TestTaskCenterVisibility 验证搜索与清空覆盖所有页，同一账号也不能改变客户回执或活动任务。
func TestTaskCenterVisibility(t *testing.T) {
	const path = "/internal/tasks"
	db := newMemberTestDatabase(t)
	routes, _ := workflowFixture(t, db, newEpisodeStorage(t))
	now := time.Now()
	rows := make([]entity.OperatorTask, 0, 26)
	for range 21 {
		rows = append(rows, centerFixtureTask(domain.WorkspaceID, "alpha", "console", domain.ID("task_"), now))
	}
	for _, status := range []string{"PENDING", "RUNNING", "FAILED", "TIMEOUT"} {
		row := centerFixtureTask(domain.WorkspaceID, "alpha", "console", domain.ID("task_"), now)
		row.Status = status
		rows = append(rows, row)
	}
	rows = append(rows, centerFixtureTask(domain.WorkspaceID, "alpha", "client", domain.ID("task_"), now),
		centerFixtureTask(domain.WorkspaceID, "beta", "console", domain.ID("task_"), now),
		centerFixtureTask("other", "alpha", "console", domain.ID("task_"), now))
	if err := db.WithContext(t.Context()).Create(&rows).Error; err != nil {
		t.Fatal("创建任务中心夹具失败")
	}
	read := func(query string) taskcenter.Page {
		return workflowResponse[taskcenter.Page](t, call(routes, http.MethodGet, path+query, consoleToken, "", "", ""), http.StatusOK)
	}
	page := read("?group=failed&query=" + url.QueryEscape("本地问候"))
	if len(page.Items) != 2 || page.Counts != (taskcenter.Counts{Active: 2, Completed: 21, Failed: 2}) || len(read("?query=%25").Items) != 0 {
		t.Fatal("状态筛选、文字搜索或跨页计数错误")
	}
	const clear = `{"group":"completed","query":"本地问候","count":21}`
	hide := path + "/hide"
	requireStatus(t, call(routes, http.MethodPost, hide, consoleToken, "https://different.example", "x", clear), http.StatusForbidden)
	requireStatus(t, call(routes, http.MethodPost, hide, publicToken, consoleOrigin, "x", clear), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, hide, consoleToken, consoleOrigin, "x", `{"group":"active","count":2}`), http.StatusBadRequest)
	requireStatus(t, call(routes, http.MethodPost, hide, consoleToken, consoleOrigin, "wrong", `{"group":"all","count":22}`), http.StatusConflict)
	if read("").Counts != page.Counts {
		t.Fatal("数量冲突未回滚")
	}
	for _, row := range rows[21:] {
		if row.Status == "FAILED" || row.Status == "TIMEOUT" {
			continue
		}
		body := testDatasetJSON(t, taskcenter.HideRequest{ID: row.ID, Count: 1})
		requireStatus(t, call(routes, http.MethodPost, hide, consoleToken, consoleOrigin, domain.ID("key_"), body), http.StatusConflict)
	}
	responses := parallelCalls(3, func(i int) *httptest.ResponseRecorder {
		return call(routes, http.MethodPost, hide, consoleToken, consoleOrigin, "clear", clear)
	})
	batch := workflowResponse[taskcenter.Batch](t, responses[0], http.StatusOK)
	for _, response := range responses[1:] {
		if workflowResponse[taskcenter.Batch](t, response, http.StatusOK) != batch {
			t.Fatal("同键清空必须重放首个批次")
		}
	}
	if batch.Count != 21 || len(read("").Items) != 4 {
		t.Fatal("清空应跨页且保留其他分类")
	}
	var saved entity.OperatorTask
	if err := db.WithContext(t.Context()).Where("workspace_id = ? AND id = ?", domain.WorkspaceID, rows[0].ID).Take(&saved).Error; err != nil || saved.CenterBatch == nil || string(saved.Output) != "private-output" {
		t.Fatal("清空不得破坏原始回执")
	}
	restore := testDatasetJSON(t, batch)
	requireStatus(t, call(routes, http.MethodPost, path+"/restore", consoleToken, consoleOrigin, "undo", restore), http.StatusOK)
	if read("").Counts != page.Counts {
		t.Fatal("撤销应恢复原始分类")
	}
	single := testDatasetJSON(t, taskcenter.HideRequest{ID: rows[0].ID, Count: 1})
	requireStatus(t, call(routes, http.MethodPost, hide, consoleToken, consoleOrigin, "single", single), http.StatusOK)
	requireStatus(t, call(routes, http.MethodPost, path+"/restore", consoleToken, consoleOrigin, "undo", restore), http.StatusOK)
	if read("").Counts.Completed != 20 {
		t.Fatal("撤销重放不得覆盖后续删除")
	}
}
