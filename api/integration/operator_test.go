// 本文件核对算子目录只通过控制台登录态读取，客户 API 不再公开目录。
package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// TestOperatorCatalogHTTP 验证旧客户目录已移除，当前目录由控制台会话读取且不泄露调用配置。
func TestOperatorCatalogHTTP(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)

	// 客户 Bearer 即使有效也不能读取已移除的目录及精确版本入口。
	requireStatus(t, call(routes, http.MethodGet, "/v1/operators", publicToken, "", "", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, "/v1/operators/test.alpha/versions/1", publicToken, "", "", ""), http.StatusNotFound)

	const catalogPath = "/internal/operators"
	requireStatus(t, accountCall(routes, http.MethodGet, catalogPath, nil, "", ""), http.StatusUnauthorized)

	version, err := operator.Builtins().Get(operator.Read, operator.DatasetNodeVersion)
	if err != nil {
		t.Fatal(err)
	}
	version.ID = "test.alpha"
	version.Version = "2"
	version.Source = "PLATFORM"
	version.Category = operator.APICategory
	version.Inputs = map[string]operator.Port{"input": operator.DatasetPort()}
	version.Outputs = map[string]operator.Port{"output": operator.DatasetPort()}
	body, err := json.Marshal(version)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.WithContext(t.Context()).Create(&entity.OperatorVersion{
		Project:    domain.WorkspaceID,
		OperatorID: version.ID,
		Version:    version.Version,
		Common:     true,
		Public:     body,
		CreatedAt:  time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	const privateURL = "https://private.example.test"
	if err := db.WithContext(t.Context()).Create(&entity.OperatorConfig{
		Project:    domain.WorkspaceID,
		OperatorID: version.ID,
		Version:    version.Version,
		Endpoint:   json.RawMessage(`{"kind":"HTTP","base_url":"https://private.example.test"}`),
	}).Error; err != nil {
		t.Fatal(err)
	}

	listed := call(routes, http.MethodGet, catalogPath, consoleToken, "", "", "")
	requireStatus(t, listed, http.StatusOK)
	assertOperators(t, listed.Body.String(), []string{version.ID, `"version":"2"`}, []string{privateURL, "base_url"})

	detail := call(routes, http.MethodGet, catalogPath+"/test.alpha/versions/2", consoleToken, "", "", "")
	requireStatus(t, detail, http.StatusOK)
	assertOperators(t, detail.Body.String(), []string{version.ID, `"version":"2"`}, []string{privateURL, "base_url"})
}
