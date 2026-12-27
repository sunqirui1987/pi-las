// 本文件验证数据集登记写入的权限、幂等和引用保护。
package main_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestConsoleDatasetSettings 验证共享成员可离线编辑、移除登记，且不影响实际录制。
func TestConsoleDatasetSettings(t *testing.T) {
	db := newMemberTestDatabase(t)
	location := datasetRoot
	location.Prefix += "project1/"
	storage := localRecordingStorage(t, location, "project1")
	storage.offline.Store(true)
	routes := assembleTestRoutes(t, db, storage)
	repo := store.NewDatasetRepository(store.NewDatabase(db))
	episodes := 2
	item := dataset.Dataset{
		ID: "ds_settings", Name: "Recording", DisplayName: "原录制", Format: dataset.LeRobotV3,
		Source: dataset.SourceKodo, Location: location, Episodes: &episodes,
	}
	other := dataset.Dataset{ID: "ds_taken", Name: "Taken", Format: dataset.LeRobotV3, Source: dataset.SourceUnbound}
	for _, record := range []dataset.Dataset{item, other} {
		if err := repo.InsertDataset(t.Context(), domain.WorkspaceID, record); err != nil {
			t.Fatal(err)
		}
	}
	legacy := dataset.Dataset{ID: "ds_legacy", Name: "Legacy", Format: dataset.LeRobotV3, Source: dataset.SourceUnbound}
	if err := repo.InsertDataset(t.Context(), "alpha", legacy); err != nil {
		t.Fatal(err)
	}
	path := consoleDatasets + "/" + item.ID
	legacyPath := consoleDatasets + "/" + legacy.ID
	const rename = `{"name":"Revised","display_name":"新版录制"}`
	requireStatus(t, call(routes, http.MethodPatch, path, publicToken, consoleOrigin, "client-edit", rename), http.StatusUnauthorized)
	requireStatus(t, call(routes, http.MethodDelete, path, consoleToken, "https://other.example.test", "cors", ""), http.StatusForbidden)
	requireStatus(t, call(routes, http.MethodPatch, legacyPath, consoleToken, consoleOrigin, "legacy-edit", rename), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodDelete, legacyPath, consoleToken, consoleOrigin, "legacy-delete", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "", rename), http.StatusBadRequest)
	requireStatus(t, call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "invalid", `{"name":"New","location":{}}`), http.StatusBadRequest)
	requireStatus(t, call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "duplicate", `{"name":"taken"}`), http.StatusConflict)

	edited := call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "edit", rename)
	replay := call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "edit", `{"name":" Revised ","display_name":"新版录制"}`)
	requireDatasetReceipt(t, edited, item.ID)
	requireDatasetReceipt(t, replay, item.ID)
	requireStatus(t, call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "edit", `{"name":"Other"}`), http.StatusConflict)
	saved := call(routes, http.MethodGet, path, consoleToken, "", "", "")
	requireStatus(t, saved, http.StatusOK)
	var current dataset.Dataset
	if err := json.Unmarshal(saved.Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	if current.Name != "Revised" || current.DisplayName != "新版录制" || current.Location != item.Location || current.Source != item.Source || current.Format != item.Format || current.Episodes == nil || *current.Episodes != episodes {
		t.Fatal("编辑只应更新登记名称和显示名称")
	}
	requireDatasetReceipt(t, call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "clear-display", `{"name":"Revised","display_name":""}`), item.ID)
	current, err := repo.Dataset(t.Context(), domain.WorkspaceID, item.ID)
	if err != nil || current.DisplayName != "" {
		t.Fatal("应能清空原显示名称")
	}
	requireDatasetReceipt(t, call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "delete", ""), item.ID)
	requireDatasetReceipt(t, call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "delete", ""), item.ID)
	requireStatus(t, call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "new-delete", ""), http.StatusNotFound)
	requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusNotFound)
	if storage.listed.Load() != 0 || storage.readCalls.Load() != 0 {
		t.Fatal("编辑和删除不得访问或修改录制对象")
	}
}

// TestConsoleDatasetDeleteKeepsSnapshot 验证数据库引用阻止删除，失败不会污染后续回执。
func TestConsoleDatasetDeleteKeepsSnapshot(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)
	repo := store.NewDatasetRepository(store.NewDatabase(db))
	item := dataset.Dataset{ID: "ds_referenced", Name: "Referenced", Format: dataset.LeRobotV3, Source: dataset.SourceUnbound}
	if err := repo.InsertDataset(t.Context(), domain.WorkspaceID, item); err != nil {
		t.Fatal(err)
	}
	snapshot := dataset.Snapshot{ID: "snap_saved", DatasetID: item.ID}
	if err := repo.InsertSnapshot(t.Context(), domain.WorkspaceID, snapshot); err != nil {
		t.Fatal(err)
	}
	path := consoleDatasets + "/" + item.ID
	response := call(routes, http.MethodDelete, path, consoleToken, consoleOrigin, "delete-ref", "")
	requireStatus(t, response, http.StatusConflict)
	if !strings.Contains(response.Body.String(), "无法删除") {
		t.Fatal("需要返回可展示的引用冲突信息")
	}
	requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusOK)
	requireDatasetReceipt(t, call(routes, http.MethodPatch, path, consoleToken, consoleOrigin, "edit-ref", `{"name":"Still here"}`), item.ID)
}

// requireDatasetReceipt 核对控制台写入回执只返回原数据集 ID。
func requireDatasetReceipt(t *testing.T, response *httptest.ResponseRecorder, id string) {
	t.Helper()
	requireStatus(t, response, http.StatusOK)
	var receipt map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil || len(receipt) != 1 || receipt["dataset_id"] != id {
		t.Fatal("数据集回执与内部协议不一致")
	}
}
