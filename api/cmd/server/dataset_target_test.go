// 本文件验证保存目标的授权与回执，使用隔离 PostgreSQL，不写七牛对象。
package main_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestDatasetTarget 覆盖普通成员预留、并发重放、结果区隔离和停用。
func TestDatasetTarget(t *testing.T) {
	db := newMemberTestDatabase(t)
	ctx := t.Context()
	grants, err := store.NewKodoRepository(store.NewDatabase(db), []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	for _, grant := range []kodo.Connection{
		{WorkspaceID: domain.WorkspaceID, Location: kodo.Location{ConnectionID: "source", Bucket: "samples", Prefix: "raw/"}},
		{WorkspaceID: "alpha", Location: kodo.Location{ConnectionID: "personal", Bucket: "samples", Prefix: "personal/"}, ResultOnly: true, UploadOrigin: "https://upload.example.test"},
		{WorkspaceID: domain.WorkspaceID, Location: kodo.Location{ConnectionID: "result", Bucket: "samples", Prefix: "results/"}, ResultOnly: true, UploadOrigin: "https://upload.example.test"},
	} {
		grant.AccessKey = "private-fixture-ak"
		grant.SecretKey = "private-fixture-sk"
		if err := grants.Save(ctx, grant, true); err != nil {
			t.Fatal(err)
		}
	}
	routes := assembleTestRoutes(t, db, nil)
	results := call(routes, http.MethodGet, consoleDatasets+"/result-locations", consoleToken, "", "", "")
	requireStatus(t, results, http.StatusOK)
	if results.Body.String() != "{\"items\":[{\"connection_id\":\"result\",\"bucket\":\"samples\",\"prefix\":\"results/\"}]}" {
		t.Fatal("只应返回获准结果区的位置")
	}
	sources := call(routes, http.MethodGet, consoleDatasets+"/locations", consoleToken, "", "", "")
	requireStatus(t, sources, http.StatusOK)
	if strings.Contains(sources.Body.String(), "result") || !strings.Contains(sources.Body.String(), "source") {
		t.Fatal("结果区不可出现在源目录列表")
	}
	browse := consoleDatasets + "/directories?connection_id=result&bucket=samples&prefix=results%2F"
	requireStatus(t, call(routes, http.MethodGet, browse, consoleToken, "", "", ""), http.StatusForbidden)
	submit := func(connection, key, name string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"connection_id":%q,"format":"LEROBOT_V3","name":%q}`, connection, name)
		return call(routes, http.MethodPost, consoleDatasets+"/targets", consoleToken, consoleOrigin, key, body)
	}
	requireStatus(t, submit("source", "denied", "清洗结果"), http.StatusForbidden)
	requireStatus(t, submit("personal", "denied", "清洗结果"), http.StatusForbidden)
	attempts := parallelCalls(4, func(_ int) *httptest.ResponseRecorder {
		return submit("result", "same", " 清洗结果 ")
	})
	for _, response := range attempts {
		requireStatus(t, response, http.StatusCreated)
		if response.Body.String() != attempts[0].Body.String() {
			t.Fatal("并发重试应返回同一目标")
		}
	}
	requireStatus(t, submit("result", "same", "不同名称"), http.StatusConflict)
	requireStatus(t, submit("result", "duplicate", "清洗结果"), http.StatusConflict)
	var ref struct {
		ID string `json:"dataset_id"`
	}
	if err := json.Unmarshal(attempts[0].Body.Bytes(), &ref); err != nil || ref.ID == "" {
		t.Fatalf("未返回保存目标标识：%v", err)
	}
	detail := call(routes, http.MethodGet, consoleDatasets+"/"+ref.ID, consoleToken, "", "", "")
	requireStatus(t, detail, http.StatusOK)
	var item dataset.Dataset
	if err := json.Unmarshal(detail.Body.Bytes(), &item); err != nil || item.Source != dataset.SourceTarget || item.Episodes != nil || item.Location.Prefix != "results/"+ref.ID+"/" {
		t.Fatalf("保存目标未正确登记：%v", err)
	}
	requireStatus(t, call(routes, http.MethodGet, consoleDatasets+"/"+ref.ID+"/preview", consoleToken, "", "", ""), http.StatusConflict)
	if err := grants.UpdateStatus(ctx, domain.WorkspaceID, "result", true); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, submit("result", "same", "清洗结果"), http.StatusForbidden)
	requireStatus(t, call(routes, http.MethodGet, consoleDatasets+"/"+ref.ID, consoleToken, "", "", ""), http.StatusOK)
}
