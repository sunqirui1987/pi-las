// 本文件通过真实路由和 PostgreSQL 验证目录登记只新增数据集；Kodo 显式模拟。
package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// TestConsoleDatasetImport 覆盖目录引用、修订冲突和幂等回执，且上传入口已关闭。
func TestConsoleDatasetImport(t *testing.T) {
	db := newMemberTestDatabase(t)
	storage := newEpisodeStorage(t)
	routes := assembleTestRoutes(t, db, storage)
	loc := datasetRoot
	loc.Prefix += "episodes/"
	storage.objects = append(storage.objects, kodo.Object{
		Key: loc.Prefix + "meta/stats.json", Hash: "fixture-stats", Size: 15, PutTime: 1,
	})
	stats := len(storage.objects) - 1
	const directoryName = "已有录制"
	browse := consoleDatasets + "/directories?connection_id=test&bucket=bucket&prefix="
	folders := call(routes, http.MethodGet, browse+"raw%2F", consoleToken, "", "", "")
	requireStatus(t, folders, http.StatusOK)
	if !strings.Contains(folders.Body.String(), "raw/episodes/") || !strings.Contains(folders.Body.String(), "next") {
		t.Fatal("子目录列表缺少录制及翻页游标")
	}
	requireStatus(t, call(routes, http.MethodGet, browse+"raw%2F&marker=next", consoleToken, "", "", ""), http.StatusOK)
	requireStatus(t, call(routes, http.MethodGet, browse+"outside%2F", consoleToken, "", "", ""), http.StatusForbidden)
	checkBody, err := json.Marshal(dataset.Registration{Format: dataset.LeRobotV3, Location: &loc})
	if err != nil {
		t.Fatal(err)
	}
	check := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", string(checkBody))
	requireStatus(t, check, http.StatusOK)
	var checked dataset.DirectoryCheck
	if err := json.Unmarshal(check.Body.Bytes(), &checked); err != nil || checked.Episodes != 2 || checked.Cameras != 1 || checked.Format != dataset.LeRobotV3 || checked.ExceedsRunLimit || checked.Revision == "" {
		t.Fatalf("目录预检结果无效: %v", err)
	}
	directory := func(name, key string, location kodo.Location) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(dataset.DirectoryImport{Name: name, Location: &location, Format: dataset.LeRobotV3, Revision: checked.Revision})
		if err != nil {
			t.Fatal(err)
		}
		return call(routes, http.MethodPost, consoleDatasets, consoleToken, consoleOrigin, key, string(body))
	}
	badRoot := loc
	badRoot.Prefix = "outside/episodes/"
	requireStatus(t, directory(directoryName, "directory", badRoot), http.StatusForbidden)
	storage.objects[stats].PutTime++
	requireStatus(t, directory(directoryName, "directory", loc), http.StatusConflict)
	storage.objects[stats].PutTime--
	storage.objects[stats].Size = dataset.MaxBundleBytes + 1
	large := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", string(checkBody))
	requireStatus(t, large, http.StatusOK)
	if !strings.Contains(large.Body.String(), "\"exceeds_run_limit\":true") {
		t.Fatal("超限录制应能校验并明确标记运行限制")
	}
	storage.objects[stats].Size = 15
	storage.objects = append(storage.objects, kodo.Object{Key: loc.Prefix + "nested/meta/info.json", Hash: "nested", PutTime: 1, Size: 10})
	nested := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", string(checkBody))
	requireStatus(t, nested, http.StatusBadRequest)
	if !strings.Contains(nested.Body.String(), "嵌套录制") {
		t.Fatal("应说明不能将嵌套录制登记为同一份录制")
	}
	storage.objects = storage.objects[:len(storage.objects)-1]
	first := directory(directoryName, "directory", loc)
	requireStatus(t, first, http.StatusCreated)
	storage.offline.Store(true)
	replay := directory(directoryName, "directory", loc)
	requireStatus(t, replay, http.StatusCreated)
	if replay.Body.String() != first.Body.String() {
		t.Fatal("引用目录的回执重放改变了数据集")
	}
	requireStatus(t, directory("另一份录制", "directory", loc), http.StatusConflict)
	storage.offline.Store(false)

	requireStatus(t, call(routes, http.MethodPost, consoleDatasets+"/upload", consoleToken, consoleOrigin, "retired-upload", "{}"), http.StatusMethodNotAllowed)

	var rows []entity.Dataset
	if err := db.WithContext(t.Context()).Where("project = ?", domain.WorkspaceID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("只应有一个共享数据集，实际 %d", len(rows))
	}
	for _, row := range rows {
		if row.Episodes == nil || *row.Episodes != 2 {
			t.Fatal("缺少实际校验的 Episode 数量")
		}
		if row.Name != directoryName || row.Source != string(dataset.SourceKodo) || row.Prefix != loc.Prefix {
			t.Fatal("引用应保留原名称和原目录")
		}
		preview := call(routes, http.MethodGet, consoleDatasets+"/"+row.ID+"/preview", consoleToken, "", "", "")
		requireStatus(t, preview, http.StatusOK)
	}
	for _, model := range []any{&entity.ExecutionRun{}, &entity.Release{}} {
		var count int64
		if err := db.WithContext(t.Context()).Model(model).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatal("新增数据集不得创建运行或交付")
		}
	}
}
