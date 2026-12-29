// 本文件使用 PostgreSQL 和显式的 Kodo 替身验证 Episode 动作标注的预览协议。
package router_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/store"
)

// actionEpisodeRow 在 SDK 的索引列中添加可空的标注字符串。
type actionEpisodeRow struct {
	episodeRow
	Actions *string `parquet:"pi_las/action_segments,optional"`
}

// TestConsoleDatasetActionSegments 验证样本相对时间、空标注、坏区间和旧修订拒绝。
func TestConsoleDatasetActionSegments(t *testing.T) {
	objects := newEpisodeStorage(t)
	rows := []actionEpisodeRow{
		{episodeRow: episodeRow{Index: 0, Length: 1, Start: 0, End: 1, From: 0, To: 0.1}},
		{episodeRow: episodeRow{Index: 1, Length: 2, Start: 1, End: 3, From: 0.1, To: 0.3}},
	}
	const key = "raw/episodes/meta/episodes/chunk-000/file-000.parquet"
	// 每次改写索引都模拟一个新的七牛对象修订。
	writeIndex := func(actions string) {
		rows[1].Actions = &actions
		body := parquetBytes(t, rows)
		objects.bodies[key] = body
		for index := range objects.objects {
			object := &objects.objects[index]
			if object.Key == key {
				object.Size = int64(len(body))
				object.PutTime++
				return
			}
		}
		t.Fatal("缺少 Episode 索引分片")
	}
	writeIndex(`[{"start":0,"end":0.08,"skill":"approach","description":"接近积木"},{"start":0.1,"end":0.2,"skill":"grasp","description":"抓取积木"}]`)
	db := newMemberTestDatabase(t)
	location := datasetRoot
	location.Prefix += "episodes/"
	item := dataset.Dataset{ID: "ds_actions", Name: "动作示例", Source: dataset.SourceKodo, Location: location}
	repo := store.NewDatasetRepository(store.NewDatabase(db))
	if err := repo.InsertDataset(t.Context(), domain.WorkspaceID, item); err != nil {
		t.Fatal(err)
	}
	routes := assembleTestRoutes(t, db, objects)
	path := consoleDatasets + "/" + item.ID + "/preview"
	preview := readConsolePreview(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""))
	if len(preview.Samples) != 2 || len(preview.Samples[0].Episode.ActionSegments) != 0 {
		t.Fatal("第一条 Episode 的空值不应产生动作标注")
	}
	sample := preview.Samples[1]
	segments := sample.Episode.ActionSegments
	if sample.Episode.Cameras[0].From != 0.1 || len(segments) != 2 || segments[0].Start != 0 ||
		segments[0].End != 0.08 || segments[1].Start != 0.1 || segments[1].End != 0.2 ||
		segments[1].Skill != "grasp" || segments[1].Description != "抓取积木" {
		t.Fatalf("第二条 Episode 应保留相对区间及空档：%+v", segments)
	}
	writeIndex(`[{"start":0,"end":0.2,"skill":"approach","description":"接近积木"}]`)
	query := url.Values{"episode": {"1"}, "camera_key": {"cam"}, "input_revision": {sample.Revision}}
	requireStatus(t, call(routes, http.MethodGet, path+"/video?"+query.Encode(), consoleToken, "", "", ""), http.StatusConflict)
	writeIndex(`[{"start":0,"end":0.15,"skill":"approach","description":"接近积木"},{"start":0.1,"end":0.2,"skill":"grasp","description":"抓取积木"}]`)
	requireStatus(t, call(routes, http.MethodGet, path, consoleToken, "", "", ""), http.StatusBadRequest)
}
