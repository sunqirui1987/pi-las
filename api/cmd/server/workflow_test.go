package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/store"
	"gorm.io/gorm"
)

// datasetWorkflowGraph 是一个数据集输入连接单个广场算子的完整工作流。
const datasetWorkflowGraph = `{"nodes":[{"id":"dataset","operator_id":"pi.dataset_read","version":"2"},{"id":"transform","operator_id":"las_embodied_caption","version":"v1","parameters":{"fps":1.005}}],"edges":[{"from":"dataset.output","to":"transform.input"}]}`

// approveWorkflowOperator 为只测草稿和发布的用例建立已通过测试的模型连接。
func approveWorkflowOperator(t *testing.T, db *gorm.DB) {
	t.Helper()
	database := store.NewDatabase(db)
	provider, err := store.NewModelConnectionRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := provider.Save(ctx, domain.WorkspaceID, modelconnection.Update{BaseURL: "https://fixture.example/v1", APIKey: "fixture-key"}); err != nil {
		t.Fatal(err)
	}
	revision, _, err := store.NewOperatorVerificationRepository(provider).State(ctx, domain.WorkspaceID, embodiedcaption.ID, embodiedcaption.Version, operator.ModelConnection)
	if err != nil {
		t.Fatal(err)
	}
	err = database.Transaction(ctx, func(tx context.Context) error {
		return store.NewOperatorVerificationRepository(provider).CompleteTest(tx, domain.WorkspaceID, embodiedcaption.ID, embodiedcaption.Version, revision)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestWorkflowHTTP 验证真实 PostgreSQL 上的账号隔离、并发修订、幂等发布和历史图。
func TestWorkflowHTTP(t *testing.T) {
	db := newMemberTestDatabase(t)
	approveWorkflowOperator(t, db)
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
	if !strings.Contains(history.Body.String(), `"fps":1.005`) {
		t.Fatal("后续发布不得改变历史版本")
	}
}
