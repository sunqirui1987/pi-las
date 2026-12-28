// 本文件通过真实路由和 PostgreSQL 验证目录登记只新增数据集；Kodo 显式模拟。
package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// consoleDatasets 是控制台数据集登记和预览的路由前缀。
const consoleDatasets = "/internal/datasets"

// directoryCheckForm 是真实路由使用的只读 LeRobot 预检表单。
type directoryCheckForm struct {
	Location storage.Location `json:"location"`
}

// TestConsoleDatasetImport 覆盖 LeRobot V3 校验、目录引用、修订冲突和幂等回执。
func TestConsoleDatasetImport(t *testing.T) {
	db := newMemberTestDatabase(t)
	fixture := newEpisodeStorage(t)
	routes := assembleTestRoutes(t, db, fixture)
	loc := datasetRoot
	loc.Prefix += "episodes/"
	fixture.objects = append(fixture.objects, storage.Object{
		Key: loc.Prefix + "meta/stats.json", Hash: "fixture-stats", Size: 15, PutTime: 1,
	})
	stats := len(fixture.objects) - 1
	const directoryName = "已有录制"
	browse := consoleDatasets + "/directories?connection_id=test&bucket=bucket&prefix="
	folders := call(routes, http.MethodGet, browse+"raw%2F", consoleToken, "", "", "")
	requireStatus(t, folders, http.StatusOK)
	if !strings.Contains(folders.Body.String(), "raw/episodes/") || !strings.Contains(folders.Body.String(), "next") {
		t.Fatal("子目录列表缺少录制及翻页游标")
	}
	requireStatus(t, call(routes, http.MethodGet, browse+"raw%2F&marker=next", consoleToken, "", "", ""), http.StatusOK)
	requireStatus(t, call(routes, http.MethodGet, browse+"outside%2F", consoleToken, "", "", ""), http.StatusForbidden)
	checkBody, err := json.Marshal(directoryCheckForm{Location: loc})
	if err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(routes, http.MethodPost, consoleDatasets, consoleToken, consoleOrigin, "format-field", `{"name":"旧表单","format":"LEROBOT_V3"}`), http.StatusBadRequest)
	requireStatus(t, call(routes, http.MethodGet, consoleDatasets+"?format=LEROBOT_V3", consoleToken, "", "", ""), http.StatusBadRequest)
	infoKey := loc.Prefix + "meta/info.json"
	currentInfo := fixture.bodies[infoKey]
	fixture.bodies[infoKey] = []byte(strings.Replace(string(currentInfo), `"v3.0"`, `"v2.1"`, 1))
	oldDirectory := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", string(checkBody))
	requireStatus(t, oldDirectory, http.StatusBadRequest)
	if !strings.Contains(oldDirectory.Body.String(), "必须声明 LeRobot v3.0") {
		t.Fatal("旧版 LeRobot 目录应在解析索引前被拒绝")
	}
	fixture.bodies[infoKey] = currentInfo
	check := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", string(checkBody))
	requireStatus(t, check, http.StatusOK)
	var checked dataset.DirectoryCheck
	if err := json.Unmarshal(check.Body.Bytes(), &checked); err != nil || checked.Episodes != 2 || checked.Cameras != 1 || checked.Revision == "" {
		t.Fatalf("目录预检结果无效: %v", err)
	}
	directory := func(name, key string, location storage.Location) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(dataset.DirectoryImport{Name: name, Location: &location, Revision: checked.Revision})
		if err != nil {
			t.Fatal(err)
		}
		return call(routes, http.MethodPost, consoleDatasets, consoleToken, consoleOrigin, key, string(body))
	}
	badRoot := loc
	badRoot.Prefix = "outside/episodes/"
	requireStatus(t, directory(directoryName, "directory", badRoot), http.StatusForbidden)
	fixture.objects[stats].PutTime++
	requireStatus(t, directory(directoryName, "directory", loc), http.StatusConflict)
	fixture.objects[stats].PutTime--
	fixture.objects = append(fixture.objects, storage.Object{Key: loc.Prefix + "nested/meta/info.json", Hash: "nested", PutTime: 1, Size: 10})
	nested := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", string(checkBody))
	requireStatus(t, nested, http.StatusBadRequest)
	if !strings.Contains(nested.Body.String(), "嵌套录制") {
		t.Fatal("应说明不能将嵌套录制登记为同一份录制")
	}
	fixture.objects = fixture.objects[:len(fixture.objects)-1]
	first := directory(directoryName, "directory", loc)
	requireStatus(t, first, http.StatusCreated)
	fixture.offline.Store(true)
	replay := directory(directoryName, "directory", loc)
	requireStatus(t, replay, http.StatusCreated)
	if replay.Body.String() != first.Body.String() {
		t.Fatal("引用目录的回执重放改变了数据集")
	}
	requireStatus(t, directory("另一份录制", "directory", loc), http.StatusConflict)
	fixture.offline.Store(false)

	requireStatus(t, call(routes, http.MethodPost, consoleDatasets+"/upload", consoleToken, consoleOrigin, "retired-upload", "{}"), http.StatusMethodNotAllowed)

	var rows []entity.Dataset
	if err := db.WithContext(t.Context()).Where("workspace_id = ?", domain.WorkspaceID).Find(&rows).Error; err != nil {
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
		if strings.Contains(preview.Body.String(), loc.Prefix) {
			t.Fatal("预览不能暴露相机对象路径")
		}
	}
}
