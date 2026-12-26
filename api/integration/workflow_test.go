package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"gorm.io/gorm"
)

// datasetWorkflowGraph 是一个数据集输入连接单个广场算子的完整工作流。
const datasetWorkflowGraph = `{"nodes":[{"id":"dataset","operator_id":"pi.dataset_read","version":"2"},{"id":"transform","operator_id":"test.dataset_transform","version":"1","parameters":{"threshold":1.005}}],"edges":[{"from":"dataset.output","to":"transform.input"}]}`

// registerWorkflowOperator 登记测试图引用的数据集端口算子，不依赖旧内置诊断节点。
func registerWorkflowOperator(t *testing.T, db *gorm.DB) {
	t.Helper()
	public := json.RawMessage(`{"operator_id":"test.dataset_transform","version":"1","name":"数据集转换","inputs":{"input":{"data_type":"pi.lerobot.dataset@1","unit":"DATASET","fields":["dataset_id","snapshot_id","format","episode_count"],"required":true}},"outputs":{"output":{"data_type":"pi.lerobot.dataset@1","unit":"DATASET","fields":["dataset_id","snapshot_id","format","episode_count"],"required":true}},"parameters_schema":{"type":"object","properties":{"threshold":{"type":"number"}},"required":["threshold"],"additionalProperties":false},"availability":"AVAILABLE","call_mode":"SYNC","description":"集成测试数据集算子","protocol_version":"1","preview":"TABLE","source":"PLATFORM","category":"测试"}`)
	version := entity.OperatorVersion{
		Project:    domain.WorkspaceID,
		OperatorID: "test.dataset_transform",
		Version:    "1",
		Common:     true,
		Public:     public,
		CreatedAt:  time.Now(),
	}
	if err := db.WithContext(t.Context()).Create(&version).Error; err != nil {
		t.Fatalf("无法登记工作流测试算子：%v", err)
	}
}

// TestWorkflowHTTP 验证真实 PostgreSQL 上的账号隔离、并发修订、幂等发布和历史图。
func TestWorkflowHTTP(t *testing.T) {
	db := newMemberTestDatabase(t)
	registerWorkflowOperator(t, db)
	routes := assembleTestRoutes(t, db, nil)
	list := "/internal/workflows"
	requireStatus(t, call(routes, http.MethodGet, list, publicToken, "", "", ""), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodPost, list, consoleToken, "https://other.example.test", "new", `{"name":"流程"}`), http.StatusForbidden)
	created := call(routes, http.MethodPost, list, consoleToken, consoleOrigin, "new", `{"name":"流程"}`)
	requireStatus(t, created, http.StatusCreated)
	var draft workflow.Draft
	if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil || draft.Revision != 1 {
		t.Fatal("新建工作流未返回初始修订")
	}
	draftURL := list + "/" + draft.ID + "/draft"
	versionURL := list + "/" + draft.ID + "/versions"
	requireStatus(t, call(routes, http.MethodPost, versionURL, publicToken, consoleOrigin, "release", `{"revision":1}`), http.StatusUnauthorized)
	update := `{"revision":1,"graph":` + datasetWorkflowGraph + "}"
	statuses := parallelCalls(2, func(index int) *httptest.ResponseRecorder {
		return call(routes, http.MethodPut, draftURL, consoleToken, consoleOrigin, fmt.Sprint(index), update)
	})
	winners := 0
	for _, response := range statuses {
		if response.Code == http.StatusOK {
			winners++
			continue
		}
		requireStatus(t, response, http.StatusConflict)
	}
	if winners != 1 {
		t.Fatalf("并发更新只能有一个成功，实际 %d", winners)
	}
	versions := parallelCalls(4, func(_ int) *httptest.ResponseRecorder {
		return call(routes, http.MethodPost, versionURL, consoleToken, consoleOrigin, "release", `{"revision":2}`)
	})
	var version workflow.Version
	for _, response := range versions {
		requireStatus(t, response, http.StatusCreated)
		if err := json.Unmarshal(response.Body.Bytes(), &version); err != nil || version.Number != 1 {
			t.Fatal("幂等发布应重放第一个版本")
		}
	}
	changed := strings.Replace(datasetWorkflowGraph, "1.005", "1.006", 1)
	changedUpdate := `{"revision":2,"graph":` + changed + "}"
	requireStatus(t, call(routes, http.MethodPut, draftURL, consoleToken, consoleOrigin, "change", changedUpdate), http.StatusOK)
	requireStatus(t, call(routes, http.MethodPost, versionURL, consoleToken, consoleOrigin, "release", `{"revision":3}`), http.StatusConflict)
	requireStatus(t, call(routes, http.MethodPost, versionURL, consoleToken, consoleOrigin, "second", `{"revision":3}`), http.StatusCreated)
	requireStatus(t, call(routes, http.MethodGet, versionURL+"/1", otherToken, "", "", ""), http.StatusUnauthorized)
	history := call(routes, http.MethodGet, versionURL+"/1", consoleToken, "", "", "")
	requireStatus(t, history, http.StatusOK)
	if !strings.Contains(history.Body.String(), `"threshold":1.005`) {
		t.Fatal("后续发布不得改变历史版本")
	}
}
