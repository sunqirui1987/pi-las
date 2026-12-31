// 本文件验证共享录制换绑，实际对象传输由本地录制模拟。
package router_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestConsoleRecordingRebind 验证换绑、幂等、原授权边界和更新后的预览。
func TestConsoleRecordingRebind(t *testing.T) {
	db := newMemberTestDatabase(t)
	database := store.NewDatabase(db)
	repo := store.NewDatasetRepository(database)
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithIdentity(t.Context(), auth.Identity{WorkspaceID: domain.WorkspaceID, Subject: "test-member", Kind: auth.ConsoleSession})
	grant := kodo.Connection{
		WorkspaceID: domain.WorkspaceID, Location: datasetRoot, Purpose: storage.Recording,
		AccessKey: "fixture-ak", SecretKey: "fixture-sk",
	}
	if err := grants.Save(ctx, grant, true); err != nil {
		t.Fatal(err)
	}
	original, replacement := datasetRoot, datasetRoot
	original.Prefix += "project1/"
	replacement.Prefix += "project2/"
	storage := twoCameraStorage(t, original, 2)
	other := twoCameraStorage(t, replacement, 3)
	newObjectIndex := len(storage.objects)
	storage.objects = append(storage.objects, other.objects...)
	maps.Copy(storage.bodies, other.bodies)
	routes := assembleTestRoutes(t, db, storage)
	episodes := 2
	item := dataset.Dataset{ID: "ds_rebind", Name: "Original", Source: dataset.SourceKodo, Location: original, Episodes: &episodes}
	fixed := dataset.Dataset{ID: "ds_fixed", Name: "Fixed", Source: dataset.SourceKodo, Location: original}
	for _, record := range []dataset.Dataset{item, fixed} {
		if err := repo.InsertDataset(ctx, domain.WorkspaceID, record); err != nil {
			t.Fatal(err)
		}
	}
	checkInput := testDatasetJSON(t, directoryCheckForm{Location: replacement})
	check := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", checkInput)
	requireStatus(t, check, http.StatusOK)
	var checked dataset.DirectoryCheck
	if err := json.Unmarshal(check.Body.Bytes(), &checked); err != nil || checked.Episodes != 3 || checked.Revision == "" {
		t.Fatalf("新目录预检应有三条 Episode 和修订: %v", err)
	}
	edit := dataset.Edit{
		Metadata: dataset.Metadata{Name: "Rebound"},
		Directory: &dataset.DirectoryEdit{
			Previous:         original,
			DirectoryBinding: dataset.DirectoryBinding{Location: replacement, Revision: checked.Revision},
		},
	}
	patch := func(id, key string, edit dataset.Edit) *httptest.ResponseRecorder {
		return call(routes, http.MethodPatch, consoleDatasets+"/"+id, consoleToken, consoleOrigin, key, testDatasetJSON(t, edit))
	}
	mismatch := *edit.Directory
	mismatch.ExpectedFormat = "MCAP"
	requireStatus(t, patch(item.ID, "mismatch", dataset.Edit{Metadata: edit.Metadata, Directory: &mismatch}), http.StatusBadRequest)
	outside := *edit.Directory
	outside.Location.Prefix = "outside/"
	requireStatus(t, patch(item.ID, "outside", dataset.Edit{Metadata: edit.Metadata, Directory: &outside}), http.StatusForbidden)
	storage.objects[newObjectIndex].PutTime++
	requireStatus(t, patch(item.ID, "a", edit), http.StatusConflict)
	storage.objects[newObjectIndex].PutTime--
	duplicate := edit
	duplicate.Name = fixed.Name
	requireStatus(t, patch(item.ID, "duplicate", duplicate), http.StatusConflict)
	unchanged, err := repo.Dataset(ctx, domain.WorkspaceID, item.ID)
	if err != nil || unchanged.Name != item.Name || unchanged.Location != original {
		t.Fatal("失败的换绑不能修改名称或目录")
	}

	// 两个不同幂等键提交同一个原位置，只能有一个完成条件更新。
	type result struct {
		key      string
		response *httptest.ResponseRecorder
	}
	start := make(chan struct{})
	responses := make(chan result, 2)
	for _, key := range []string{"a", "b"} {
		go func() {
			<-start
			responses <- result{key: key, response: patch(item.ID, key, edit)}
		}()
	}
	close(start)
	first, second := <-responses, <-responses
	if first.response.Code != http.StatusOK {
		first, second = second, first
	}
	requireDatasetReceipt(t, first.response, item.ID)
	requireStatus(t, second.response, http.StatusConflict)
	storage.offline.Store(true)
	requireDatasetReceipt(t, patch(item.ID, first.key, edit), item.ID)
	storage.offline.Store(false)
	current, err := repo.Dataset(ctx, domain.WorkspaceID, item.ID)
	if err != nil || current.Name != edit.Name || current.Location != replacement || current.Episodes == nil || *current.Episodes != 3 {
		t.Fatalf("同一登记应更新名称、目录与 Episode 数量: %v", err)
	}
	preview := call(routes, http.MethodGet, consoleDatasets+"/"+item.ID+"/preview", consoleToken, "", "", "")
	requireStatus(t, preview, http.StatusOK)
	var samples dataset.Preview
	if err := json.Unmarshal(preview.Body.Bytes(), &samples); err != nil || len(samples.Samples) != 3 {
		t.Fatalf("当前预览应读取新的三条 Episode: %v", err)
	}
	storage.revoked.Store(true)
	requireStatus(t, patch(item.ID, first.key, edit), http.StatusForbidden)
}
