// 本文件使用真实路由和隔离 PostgreSQL 检验工作流目录的删除边界。
package router_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
)

// TestDeleteWorkflow 验证跨源和非维护者被拒绝，创建人及管理员可删除工作流。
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
	requireStatus(t, call(logged, http.MethodDelete, path, consoleToken, consoleOrigin, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(logged, http.MethodGet, path, other, "", ""), http.StatusOK)
	deleted := accountCall(logged, http.MethodDelete, path, other, consoleOrigin, "")
	requireStatus(t, deleted, http.StatusNoContent)
	requireStatus(t, accountCall(logged, http.MethodGet, path, other, "", ""), http.StatusNotFound)
	requireStatus(t, accountCall(logged, http.MethodDelete, path, other, consoleOrigin, ""), http.StatusNotFound)

	if strings.Contains(logs.String(), name) || strings.Contains(logs.String(), other.Value) {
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
			if requestID == "" || event["request_id"] != requestID || event["workflow_id"] != flow.ID || event["actor_id"] != "beta" {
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
	requireStatus(t, call(routes, http.MethodDelete, consoleWorkflows+"/"+flow.ID, consoleToken, consoleOrigin, "", ""), http.StatusNoContent)
}

// TestFirstWorkflowRunAndDeleteRace 确认首次运行与删除只能成功一方。
func TestFirstWorkflowRunAndDeleteRace(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes, _ := workflowFixture(t, db, newEpisodeStorage(t))
	change := workflow.Change{
		Name:  "运行与删除竞争",
		Graph: workflow.Graph{Edges: []workflow.Edge{{From: workflow.InputNode, To: workflow.OutputNode}}},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	path := consoleWorkflows + "/" + flow.ID
	input := workflow.RunRequest{Revision: flow.Revision, DatasetID: workflowRecording(t, db, routes)}
	body := testDatasetJSON(t, input)
	responses := parallelCalls(2, func(index int) *httptest.ResponseRecorder {
		if index == 0 {
			return call(routes, http.MethodPost, path+"/runs", consoleToken, consoleOrigin, "run-delete-race", body)
		}
		return call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "", "")
	})
	if responses[0].Code == http.StatusAccepted {
		requireStatus(t, responses[1], http.StatusConflict)
		requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusOK)
		return
	}
	requireStatus(t, responses[1], http.StatusNoContent)
	requireStatus(t, responses[0], http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusNotFound)
}
