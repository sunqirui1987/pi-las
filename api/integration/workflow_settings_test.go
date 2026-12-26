package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// TestWorkflowCreateHTTP 验证创建请求只接受名称，且无效请求不写入工作流。
func TestWorkflowCreateHTTP(t *testing.T) {
	routes := newMemberTestRouter(t, nil)
	const path = "/internal/workflows"
	const input = `{"name":"  新工作流  "}`
	created := call(routes, "POST", path, consoleToken, consoleOrigin, "create", input)
	requireStatus(t, created, http.StatusCreated)
	var draft workflow.Draft
	if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil {
		t.Fatalf("无法读取新建草稿：%v", err)
	}
	if draft.ID == "" || draft.Name != "新工作流" || draft.Revision != 1 || len(draft.Graph.Nodes) != 0 || len(draft.Graph.Edges) != 0 {
		t.Fatal("新建工作流应返回修订为 1 的空白草稿")
	}
	removedInput := `{"name":"副本","source_workflow_id":"` + draft.ID + `"}`
	requireStatus(t, call(routes, "POST", path, consoleToken, consoleOrigin, "removed-field", removedInput), http.StatusBadRequest)
	listed := call(routes, "GET", path, consoleToken, "", "", "")
	requireStatus(t, listed, http.StatusOK)
	var list struct {
		Items []workflow.Draft `json:"items"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &list); err != nil {
		t.Fatalf("无法读取工作流列表：%v", err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != draft.ID {
		t.Fatal("带有已删除字段的请求不能创建工作流")
	}
}

// TestWorkflowSettingsHTTP 验证改名与软删除的权限、幂等和历史引用。
func TestWorkflowSettingsHTTP(t *testing.T) {
	db := newMemberTestDatabase(t)
	registerWorkflowOperator(t, db)
	routes := assembleTestRoutes(t, db, nil)
	list := "/internal/workflows"
	draft := createNamedWorkflow(t, routes, list, "first")
	other := createNamedWorkflow(t, routes, list, "second")
	foreign := entity.Workflow{Project: "beta", ID: "wf_beta", Name: "隔离", Revision: 1, Graph: json.RawMessage(datasetWorkflowGraph)}
	if err := db.WithContext(t.Context()).Create(&foreign).Error; err != nil {
		t.Fatal("无法创建其他账号的工作流")
	}
	path := list + "/" + draft.ID
	versions := path + "/versions"
	update := `{"revision":1,"graph":` + datasetWorkflowGraph + "}"
	requireStatus(t, call(routes, "PUT", path+"/draft", consoleToken, consoleOrigin, "graph", update), http.StatusOK)
	requireStatus(t, call(routes, "POST", versions, consoleToken, consoleOrigin, "release", `{"revision":2}`), http.StatusCreated)
	for _, method := range []string{"PATCH", "DELETE"} {
		requireStatus(t, call(routes, method, path, publicToken, consoleOrigin, "denied", `{"name":"重命名"}`), http.StatusUnauthorized)
		requireStatus(t, call(routes, method, path, consoleToken, "https://other.example.test", "denied", `{"name":"重命名"}`), http.StatusForbidden)
		requireStatus(t, call(routes, method, list+"/"+foreign.ID, consoleToken, consoleOrigin, "denied", `{"name":"重命名"}`), http.StatusNotFound)
	}
	requireStatus(t, call(routes, "PATCH", path, consoleToken, consoleOrigin, "bad", `{"name":" "}`), http.StatusBadRequest)
	requireStatus(t, call(routes, "PATCH", path, consoleToken, consoleOrigin, "bad", `{"name":"名称","revision":2}`), http.StatusBadRequest)
	rename := `{"name":"  新名称  "}`
	first := call(routes, "PATCH", path, consoleToken, consoleOrigin, "rename", rename)
	requireStatus(t, first, http.StatusOK)
	again := call(routes, "PATCH", path, consoleToken, consoleOrigin, "rename", rename)
	requireStatus(t, again, http.StatusOK)
	if again.Body.String() != first.Body.String() {
		t.Fatal("重复配置必须返回原回执")
	}
	requireStatus(t, call(routes, "PATCH", path, consoleToken, consoleOrigin, "rename", `{"name":"另一个名称"}`), http.StatusConflict)
	read := call(routes, "GET", path, consoleToken, "", "", "")
	requireStatus(t, read, http.StatusOK)
	var renamed workflow.Draft
	if err := json.Unmarshal(read.Body.Bytes(), &renamed); err != nil || renamed.Name != "新名称" || renamed.Revision != 2 || renamed.Latest != 1 || len(renamed.Graph.Edges) != 1 {
		t.Fatal("改名应只更新名称")
	}
	before := call(routes, "GET", versions+"/1", consoleToken, "", "", "")
	requireStatus(t, before, http.StatusOK)
	deletes := parallelCalls(2, func(_ int) *httptest.ResponseRecorder {
		return call(routes, "DELETE", path, consoleToken, consoleOrigin, "delete", "")
	})
	for _, response := range deletes {
		requireStatus(t, response, http.StatusOK)
	}
	requireStatus(t, call(routes, "DELETE", list+"/"+other.ID, consoleToken, consoleOrigin, "delete", ""), http.StatusConflict)
	requireStatus(t, call(routes, "DELETE", path, consoleToken, consoleOrigin, "delete-again", ""), http.StatusNotFound)
	requireStatus(t, call(routes, "GET", path, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, "PATCH", path, consoleToken, consoleOrigin, "rename-deleted", rename), http.StatusNotFound)
	requireStatus(t, call(routes, "GET", versions+"/1", consoleToken, "", "", ""), http.StatusNotFound)
	remaining := call(routes, "GET", list, consoleToken, "", "", "")
	requireStatus(t, remaining, http.StatusOK)
	if strings.Contains(remaining.Body.String(), draft.ID) || !strings.Contains(remaining.Body.String(), other.ID) {
		t.Fatal("应只移除所选工作流，其他同名工作流不受影响")
	}
	var saved entity.WorkflowVersion
	if err := db.WithContext(t.Context()).Where("project = ? AND workflow_id = ? AND version = ?", domain.WorkspaceID, draft.ID, 1).Take(&saved).Error; err != nil {
		t.Fatal("删除后必须保留运行所需的不可变版本")
	}
	version := workflow.Version{ID: saved.WorkflowID, Number: saved.Version}
	if err := json.Unmarshal(saved.Graph, &version.Graph); err != nil {
		t.Fatal("删除后历史版本必须仍可读取")
	}
	encoded, err := json.Marshal(version)
	if err != nil || string(encoded) != before.Body.String() {
		t.Fatal("改名和删除不得改写历史版本")
	}
}

// TestWorkflowDeleteWithConcurrentWrites 验证保存或发布与删除并发时，工作流不会重新出现。
func TestWorkflowDeleteWithConcurrentWrites(t *testing.T) {
	db := newMemberTestDatabase(t)
	registerWorkflowOperator(t, db)
	routes := assembleTestRoutes(t, db, nil)
	list := "/internal/workflows"
	draft := createNamedWorkflow(t, routes, list, "new")
	path := list + "/" + draft.ID
	versions := path + "/versions"
	update := `{"revision":1,"graph":` + datasetWorkflowGraph + "}"
	responses := parallelCalls(3, func(index int) *httptest.ResponseRecorder {
		switch index {
		case 0:
			return call(routes, "DELETE", path, consoleToken, consoleOrigin, "delete", "")
		case 1:
			return call(routes, "PUT", path+"/draft", consoleToken, consoleOrigin, "save", update)
		default:
			return call(routes, "POST", versions, consoleToken, consoleOrigin, "version", `{"revision":2}`)
		}
	})
	requireStatus(t, responses[0], http.StatusOK)
	switch responses[1].Code {
	case http.StatusOK, http.StatusConflict, http.StatusNotFound:
	default:
		t.Fatalf("并发保存返回异常状态 %d", responses[1].Code)
	}
	switch responses[2].Code {
	case http.StatusCreated, http.StatusConflict, http.StatusNotFound:
	default:
		t.Fatalf("并发发布返回异常状态 %d", responses[2].Code)
	}
	requireStatus(t, call(routes, "GET", path, consoleToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, "PUT", path+"/draft", consoleToken, consoleOrigin, "new-save", update), http.StatusNotFound)
	requireStatus(t, call(routes, "POST", versions, consoleToken, consoleOrigin, "new-version", `{"revision":2}`), http.StatusNotFound)
}

// createNamedWorkflow 为测试创建同名工作流，用不同幂等键区分操作。
func createNamedWorkflow(t *testing.T, routes http.Handler, list, key string) workflow.Draft {
	t.Helper()
	response := call(routes, "POST", list, consoleToken, consoleOrigin, key, `{"name":"同名工作流"}`)
	requireStatus(t, response, http.StatusCreated)
	var draft workflow.Draft
	if err := json.Unmarshal(response.Body.Bytes(), &draft); err != nil || draft.ID == "" {
		t.Fatal("新建工作流未返回 ID")
	}
	return draft
}
