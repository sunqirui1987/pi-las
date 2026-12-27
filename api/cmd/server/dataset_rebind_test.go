// 本文件验证共享录制换绑与固定快照，实际对象传输由本地录制模拟。
package main_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestConsoleRecordingRebind 验证换绑、幂等、原授权边界和新旧快照各自可读取。
func TestConsoleRecordingRebind(t *testing.T) {
	db := newMemberTestDatabase(t)
	database := store.NewDatabase(db)
	repo := store.NewDatasetRepository(database)
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithIdentity(t.Context(), auth.Identity{WorkspaceID: domain.WorkspaceID, Subject: "test-member", Kind: auth.ConsoleSession})
	grant := kodo.Connection{WorkspaceID: domain.WorkspaceID, Location: datasetRoot, AccessKey: "fixture-ak", SecretKey: "fixture-sk"}
	if err := grants.Save(ctx, grant, true); err != nil {
		t.Fatal(err)
	}
	original, replacement := datasetRoot, datasetRoot
	original.Prefix += "project1/"
	replacement.Prefix += "project2/"
	storage := localRecordingStorage(t, original, "project1")
	other := localRecordingStorage(t, replacement, "project2")
	newObjectIndex := len(storage.objects)
	storage.objects = append(storage.objects, other.objects...)
	maps.Copy(storage.bodies, other.bodies)
	routes := assembleTestRoutes(t, db, storage)
	data := dataset.NewRunData(repo, &executionStorage{grants: grants, source: storage})
	episodes := 2
	item := dataset.Dataset{ID: "ds_rebind", Name: "Original", Format: dataset.LeRobotV3, Source: dataset.SourceKodo, Location: original, Episodes: &episodes}
	fixed := dataset.Dataset{ID: "ds_fixed", Name: "Fixed", Format: dataset.LeRobotV3, Source: dataset.SourceKodo, Location: original, PublishedSnapshotID: "snap_published"}
	target := dataset.Dataset{ID: "ds_target_rebind", Name: "Target", Format: dataset.LeRobotV3, Source: dataset.SourceTarget, Location: original}
	for _, record := range []dataset.Dataset{item, fixed, target} {
		if err := repo.InsertDataset(ctx, domain.WorkspaceID, record); err != nil {
			t.Fatal(err)
		}
	}
	before, err := data.Freeze(ctx, item.ID)
	if err != nil || len(before.Members) != 2 {
		t.Fatalf("准备原录制快照失败: %v", err)
	}
	if err := data.SaveSnapshot(ctx, before); err != nil {
		t.Fatal(err)
	}
	checkInput := testDatasetJSON(t, dataset.Registration{Format: item.Format, Location: &replacement})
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
	requireStatus(t, patch(fixed.ID, "fixed", edit), http.StatusConflict)
	requireStatus(t, patch(target.ID, "target", edit), http.StatusConflict)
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
	pinned, _, err := data.ReadSnapshot(ctx, before.ID)
	if err != nil || pinned.Location != original || len(pinned.Members) != 2 {
		t.Fatalf("历史运行须按原目录读取两条 Episode: %v", err)
	}
	after, err := data.Freeze(ctx, item.ID)
	if err != nil || after.Location != replacement || len(after.Members) != 3 {
		t.Fatalf("新运行须按新目录固定三条 Episode: %v", err)
	}
	storage.revoked.Store(true)
	requireStatus(t, patch(item.ID, first.key, edit), http.StatusForbidden)
}
