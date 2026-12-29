// 本文件通过真实路由和临时测试 schema 验证任务中心的合并与授权。
package router_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/taskcenter"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// TestTaskCenterReceipts 核对混合分页、同一时间边界、私人回执和安全日志。
func TestTaskCenterReceipts(t *testing.T) {
	const path = "/internal/tasks"
	db := newMemberTestDatabase(t)
	promoteFixtureActor(t, db)
	other := workflowOtherMember(t, db)
	routes, pool := workflowFixture(t, db, newEpisodeStorage(t))
	flow := saveFixtureWorkflow(t, routes)
	taskReceipt(t, submitOperator(routes, testOperators, consoleToken, "qualify", helloTask, robot, false), http.StatusAccepted, "PENDING")
	runQueuedStep(t, t.Context(), pool)
	qualified := workflowResponse[taskcenter.Page](t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusOK)
	if len(qualified.Items) != 1 || qualified.Items[0].Kind != "test" || qualified.Items[0].Name != "Hello World" {
		t.Fatal("管理员应看到本人已完成的算子资格测试和名称")
	}
	testID := qualified.Items[0].ID
	userTask := taskReceipt(t, submitOperator(routes, memberOperators, consoleToken, "center-run", helloTask, robot, false), http.StatusAccepted, "PENDING")
	clientTask := taskReceipt(t, submitOperator(routes, clientOperators, publicToken, "center-client", helloTask, robot, false), http.StatusAccepted, "PENDING")
	input := workflow.RunRequest{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	flowPath := consoleWorkflows + "/" + flow.ID + "/runs"
	queued := call(routes, http.MethodPost, flowPath, consoleToken, consoleOrigin, "center-workflow", testDatasetJSON(t, input))
	run := workflowResponse[workflow.RunView](t, queued, http.StatusAccepted)
	for range 3 {
		runQueuedStep(t, t.Context(), pool)
	}
	finished := call(routes, http.MethodGet, flowPath+"/"+run.ID, consoleToken, "", "", "")
	if details := workflowResponse[workflow.RunView](t, finished, http.StatusOK); len(details.Steps) == 0 {
		t.Fatal("原工作流回执应可查看步骤")
	}
	// 删除已完成运行的定义后，任务中心仍应从原快照读取名称及回执。
	requireStatus(t, call(routes, http.MethodDelete, consoleWorkflows+"/"+flow.ID, consoleToken, consoleOrigin, "", ""), http.StatusNoContent)
	requireStatus(t, call(routes, http.MethodGet, flowPath+"/"+run.ID, consoleToken, "", "", ""), http.StatusOK)
	var children []entity.OperatorTask
	if err := db.WithContext(t.Context()).Select("id").Where("workspace_id = ? AND purpose = ?", domain.WorkspaceID, "workflow").Find(&children).Error; err != nil || len(children) == 0 {
		t.Fatal("测试需要已创建的内部子算子")
	}
	memberTask := centerFixtureTask(domain.WorkspaceID, "beta", "console", domain.ID("task_"), run.StartedAt)
	memberTest := centerFixtureTask(domain.WorkspaceID, "beta", "test", domain.ID("task_"), run.StartedAt)
	foreignTask := centerFixtureTask("different-workspace", "alpha", "console", domain.ID("task_"), run.StartedAt)
	rows := []entity.OperatorTask{memberTask, memberTest, foreignTask}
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
	if seen[testID].Status != "COMPLETED" || seen[userTask.Metadata.ID].Status != "COMPLETED" || seen[run.ID].ResourceID != flow.ID {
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
		t.Fatal("普通成员只能看到本人普通运行，不可读取资格测试")
	}
	requireStatus(t, accountCall(routes, http.MethodGet, flowPath+"/"+run.ID, other, "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, path, publicToken, "", "", ""), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodGet, path, "", "", "", ""), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodGet, "/v1/tasks", publicToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodPost, path, consoleToken, consoleOrigin, "", ""), http.StatusMethodNotAllowed)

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
		OperatorID:  helloTask,
		Status:      "COMPLETED",
		SubmittedAt: at,
		Input:       []byte("private-input"),
		Output:      []byte("private-output"),
		UpstreamID:  "private-upstream",
	}
}
