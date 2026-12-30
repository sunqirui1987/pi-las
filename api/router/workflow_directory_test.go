// 本文件使用真实路由和临时测试 schema 检验工作流目录的预览和删除边界。
package router_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
)

// TestWorkflowPreview 验证目录展示当前坐标和连线，同时排除节点绑定和其他成员的运行信息。
func TestWorkflowPreview(t *testing.T) {
	db := newMemberTestDatabase(t)
	other := workflowOtherMember(t, db)
	routes, _ := workflowFixture(t, db, nil)
	flow := saveFixtureWorkflow(t, routes)
	node := &flow.Graph.Nodes[0]
	node.X = -80
	node.Y = 215.5
	node.Steps = fixtureBindings("run", binding.Input{Source: "literal", Value: []byte(`"private-example-input"`)})
	updateCacheGraph(t, routes, flow)
	response := accountCall(routes, http.MethodGet, consoleWorkflows, other, "", "")
	items := workflowResponse[struct{ Items []workflow.DirectoryItem }](t, response, http.StatusOK).Items
	if len(items) != 1 || items[0].ID != flow.ID {
		t.Fatal("其他成员应看到同一工作流")
	}
	preview := items[0].Preview
	expected := workflow.PreviewNode{ID: node.ID, X: node.X, Y: node.Y}
	if len(preview.Nodes) != 1 || preview.Nodes[0] != expected || !slices.Equal(preview.Edges, flow.Graph.Edges) {
		t.Fatal("缩略图应投影最后保存的节点位置和连线")
	}
	for _, field := range []string{"private-example-input", "bindings", "parameters", "system:" + greetingTask, "last_run_at", "last_run_status"} {
		if strings.Contains(response.Body.String(), field) {
			t.Fatalf("工作流目录不应包含 %s", field)
		}
	}
}

// TestWorkflowPreviewFailure 验证损坏的布局可以通过请求编号排查，不泄露定义或会话。
func TestWorkflowPreviewFailure(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := workflowFixture(t, db, nil)
	flow := saveFixtureWorkflow(t, routes)
	result := db.WithContext(t.Context()).Model(&entity.WorkflowDefinition{}).
		Where("workspace_id = ? AND id = ? AND revision = ?", domain.WorkspaceID, flow.ID, flow.Revision).
		Update("graph", []byte(`{"nodes":"private-input-marker"}`))
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("未能在临时测试库中模拟损坏的工作流定义")
	}
	var logs bytes.Buffer
	logger := logging.New(&logs)
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	response := call(logged, http.MethodGet, consoleWorkflows, consoleToken, "", "", "")
	requireStatus(t, response, http.StatusInternalServerError)
	requestID := response.Header().Get(handler.RequestIDHeader)
	for _, value := range []string{requestID, "read_preview", "invalid_graph"} {
		if value == "" || !strings.Contains(logs.String(), value) {
			t.Fatal("预览读取失败应能按请求编号、操作及原因排查")
		}
	}
	for _, value := range []string{"private-input-marker", consoleToken} {
		if strings.Contains(logs.String(), value) || strings.Contains(response.Body.String(), value) {
			t.Fatal("预览读取失败不应在日志或响应中暴露定义或凭证")
		}
	}
}

// TestDeleteWorkflow 验证成员可以删除其他成员的工作流，拒绝跨源写入并记录真实操作人。
func TestDeleteWorkflow(t *testing.T) {
	db := newMemberTestDatabase(t)
	other := workflowOtherMember(t, db)
	routes, _ := workflowFixture(t, db, nil)
	var logs bytes.Buffer
	logger := logging.New(&logs)
	logged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(logging.WithLogger(r.Context(), logger)))
	})
	const name = "不应写入日志的工作流名称"
	body := testDatasetJSON(t, workflow.Change{Name: name})
	created := accountCall(logged, http.MethodPost, consoleWorkflows, other, consoleOrigin, body)
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID
	requireStatus(t, accountCall(logged, http.MethodDelete, path, other, "https://outside.example.test", ""), http.StatusForbidden)
	requireStatus(t, call(logged, http.MethodDelete, path, publicToken, consoleOrigin, "", ""), http.StatusUnauthorized)
	requireStatus(t, accountCall(logged, http.MethodGet, path, other, "", ""), http.StatusOK)
	deleted := call(logged, http.MethodDelete, path, consoleToken, consoleOrigin, "", "")
	requireStatus(t, deleted, http.StatusNoContent)
	requireStatus(t, accountCall(logged, http.MethodGet, path, other, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(logged, http.MethodDelete, path, other, consoleOrigin, ""), http.StatusNotFound)

	if strings.Contains(logs.String(), name) || strings.Contains(logs.String(), other.Value) || strings.Contains(logs.String(), consoleToken) {
		t.Fatal("删除流程日志包含名称或会话凭证")
	}
	requestID := deleted.Header().Get(handler.RequestIDHeader)
	removed := 0
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("无法解析日志：%v", err)
		}
		if event["msg"] == "workflow.deleted" {
			removed++
			if requestID == "" || event["request_id"] != requestID || event["workflow_id"] != flow.ID || event["actor_id"] != "alpha" {
				t.Fatal("删除日志缺少请求、工作流或操作人编号")
			}
		}
	}
	if removed != 1 {
		t.Fatalf("只有提交成功才记录删除，实际记录 %d 次", removed)
	}

	promoteFixtureActor(t, db)
	created = accountCall(routes, http.MethodPost, consoleWorkflows, other, consoleOrigin, body)
	flow = workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path = consoleWorkflows + "/" + flow.ID
	migrator := db.WithContext(t.Context()).Migrator()
	const unavailable = "workflow_definition_unavailable"
	if err := migrator.RenameTable(&entity.WorkflowDefinition{}, unavailable); err != nil {
		t.Fatal("无法在临时测试 schema 模拟定义写入失败")
	}
	logs.Reset()
	failed := call(logged, http.MethodDelete, path, consoleToken, consoleOrigin, "", "")
	requireStatus(t, failed, http.StatusInternalServerError)
	if strings.Contains(logs.String(), "workflow.deleted") || !strings.Contains(logs.String(), "42P01") ||
		!strings.Contains(logs.String(), "删除工作流") || !strings.Contains(logs.String(), failed.Header().Get(handler.RequestIDHeader)) {
		t.Fatal("写入失败只应记录可关联的数据库诊断")
	}
	if err := migrator.RenameTable(unavailable, &entity.WorkflowDefinition{}); err != nil {
		t.Fatal("无法恢复临时测试表")
	}
	requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusOK)
	requireStatus(t, call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "", ""), http.StatusNoContent)
}

// TestFirstWorkflowRunAndDeleteRace 确认删除阻止后续受理，先提交的运行保留原回执。
func TestFirstWorkflowRunAndDeleteRace(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := workflowFixture(t, db, newEpisodeStorage(t))
	change := workflow.Change{
		Name:  "运行与删除竞争",
		Graph: graph.Canvas{Edges: []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID
	input := flowrun.Request{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	body := testDatasetJSON(t, input)
	responses := parallelCalls(2, func(index int) *httptest.ResponseRecorder {
		if index == 0 {
			return call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "run-delete-race", body)
		}
		return call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "", "")
	})
	requireStatus(t, responses[1], http.StatusNoContent)
	requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "after-delete", body), http.StatusNotFound)
	if responses[0].Code == http.StatusAccepted {
		run := workflowResponse[flowrun.View](t, responses[0], http.StatusAccepted)
		requireStatus(t, call(routes, http.MethodGet, path+"/runs/"+run.ID, consoleToken, "", "", ""), http.StatusOK)
		return
	}
	requireStatus(t, responses[0], http.StatusNotFound)
}

// TestSharedWorkflowEdits 验证工作台成员可修改他人画布，保留创建记录并拒绝过期保存。
func TestSharedWorkflowEdits(t *testing.T) {
	db := newMemberTestDatabase(t)
	other := workflowOtherMember(t, db)
	routes, _ := workflowFixture(t, db, nil)
	flow := saveFixtureWorkflow(t, routes)
	path := consoleWorkflows + "/" + flow.ID
	change := workflow.Change{
		Name:     "成员协作修改",
		Revision: flow.Revision,
		Graph:    flow.Graph,
	}
	body := testDatasetJSON(t, change)
	updated := accountCall(routes, http.MethodPut, path, other, consoleOrigin, body)
	shared := workflowResponse[workflow.Detail](t, updated, http.StatusOK)
	if shared.Creator != "alpha" || shared.Revision != flow.Revision+1 || shared.Name != change.Name {
		t.Fatal("协作保存必须保留原创建人并推进修订")
	}
	requireStatus(t, call(routes, http.MethodPut, path, consoleToken, consoleOrigin, "", body), http.StatusConflict)
	current := workflowResponse[workflow.Detail](t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusOK)
	if current.Name != shared.Name || current.Revision != shared.Revision {
		t.Fatal("原创建人应能读到协作成员已保存的最新内容")
	}
}
