// 本文件通过真实路由与 PostgreSQL 验证录制浏览，显式模拟 Kodo 对象存储。
package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestConsoleDatasetVideo 检查共享分片的精确边界和实际访问权限。
func TestConsoleDatasetVideo(t *testing.T) {
	objects := loadPreviewRecording(t, "../../data/input/embodied-caption-demo")
	db := newMemberTestDatabase(t)
	location := datasetRoot
	location.Prefix += "episodes/"
	item := dataset.Dataset{ID: "ds_recording", Name: "录制", Source: dataset.SourceKodo, Location: location}
	repo := store.NewDatasetRepository(store.NewDatabase(db))
	if err := repo.InsertDataset(t.Context(), domain.WorkspaceID, item); err != nil {
		t.Fatal(err)
	}
	legacy := item
	legacy.ID = "ds_personal_recording"
	if err := repo.InsertDataset(t.Context(), "alpha", legacy); err != nil {
		t.Fatal(err)
	}
	routes := assembleTestRoutes(t, db, objects)
	path := consoleDatasets + "/" + item.ID + "/preview"
	get := func(path, token string) *httptest.ResponseRecorder {
		return call(routes, http.MethodGet, path, token, "", "", "")
	}
	preview := readConsolePreview(t, get(path+"?page=1", consoleToken))
	if preview.Page != 1 || preview.Total != 2 || len(preview.Samples) != 2 {
		t.Fatal("索引应包含两条 Episode")
	}
	for index, label := range []string{"把红色积木放入右侧托盘", "把蓝色积木放入左侧托盘"} {
		episode := preview.Samples[index].Episode
		if len(episode.Tasks) != 1 || episode.Tasks[0] != label {
			t.Fatal("任务文本必须对应各自的 Episode")
		}
		if len(episode.ActionSegments) != 0 {
			t.Fatal("没有扩展列时不应生成动作标注")
		}
	}
	const camera = "observation.images.front"
	videoPath := func(sample dataset.PreviewSample, key string) string {
		query := url.Values{
			"episode":        {strconv.FormatInt(sample.Episode.Index, 10)},
			"camera_key":     {key},
			"input_revision": {sample.Revision},
		}
		return path + "/video?" + query.Encode()
	}
	first := videoPath(preview.Samples[0], camera)
	requireStatus(t, get(first, ""), http.StatusUnauthorized)
	requireStatus(t, get(first, publicToken), http.StatusUnauthorized)
	requireStatus(t, get(strings.Replace(first, item.ID, legacy.ID, 1), consoleToken), http.StatusNotFound)
	requireStatus(t, get(videoPath(preview.Samples[0], "observation.images.missing"), consoleToken), http.StatusNotFound)
	for index, sample := range preview.Samples {
		response := get(videoPath(sample, camera), consoleToken)
		requireStatus(t, response, http.StatusOK)
		if response.Header().Get("Content-Type") != "video/mp4" || response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Fatal("视频响应必须为不可缓存的同源 MP4")
		}
		assertEpisodeColor(t, response.Body.Bytes(), index == 0)
	}
	for index := range objects.objects {
		if strings.HasSuffix(objects.objects[index].Key, ".mp4") {
			objects.objects[index].PutTime++
		}
	}
	requireStatus(t, get(first, consoleToken), http.StatusConflict)
	current := readConsolePreview(t, get(path, consoleToken))
	objects.revoked.Store(true)
	requireStatus(t, get(videoPath(current.Samples[0], camera), consoleToken), http.StatusForbidden)
}

// TestConsoleDatasetPreviewPagination 使用完整索引验证末页不会遗漏或重复录制。
func TestConsoleDatasetPreviewPagination(t *testing.T) {
	const total = 21
	objects := newEpisodeStorage(t)
	rows := make([]episodeRow, total)
	for index := range rows {
		start := int64(index)
		rows[index] = episodeRow{Index: start, Length: 1, Start: start, End: start + 1, From: float64(start) / 10, To: float64(start+1) / 10}
	}
	for index := range objects.objects {
		object := &objects.objects[index]
		body := objects.bodies[object.Key]
		switch {
		case strings.HasSuffix(object.Key, "/meta/info.json"):
			count := strconv.Itoa(total)
			body = []byte(strings.NewReplacer(
				`"total_episodes":2`, `"total_episodes":`+count,
				`"total_frames":3`, `"total_frames":`+count,
			).Replace(string(body)))
		case strings.Contains(object.Key, "/meta/episodes/"):
			body = parquetBytes(t, rows)
		}
		objects.bodies[object.Key] = body
		object.Size = int64(len(body))
	}
	db := newMemberTestDatabase(t)
	location := datasetRoot
	location.Prefix += "episodes/"
	item := dataset.Dataset{ID: "ds_paginated", Name: "分页录制", Source: dataset.SourceKodo, Location: location}
	repo := store.NewDatasetRepository(store.NewDatabase(db))
	if err := repo.InsertDataset(t.Context(), domain.WorkspaceID, item); err != nil {
		t.Fatal(err)
	}
	routes := assembleTestRoutes(t, db, objects)
	path := consoleDatasets + "/" + item.ID + "/preview"
	first := readConsolePreview(t, call(routes, http.MethodGet, path+"?page=1", consoleToken, "", "", ""))
	last := readConsolePreview(t, call(routes, http.MethodGet, path+"?page=2", consoleToken, "", "", ""))
	if first.Page != 1 || first.Total != total || len(first.Samples) != 20 || first.Samples[19].Episode.Index != 19 {
		t.Fatal("第一页应返回 Episode 0 到 19 及完整总数")
	}
	if last.Page != 2 || last.Total != total || len(last.Samples) != 1 || last.Samples[0].Episode.Index != 20 {
		t.Fatal("末页应恰好返回 Episode 20")
	}
}

// readConsolePreview 验证状态并读取控制台索引协议。
func readConsolePreview(t *testing.T, response *httptest.ResponseRecorder) dataset.Preview {
	t.Helper()
	requireStatus(t, response, http.StatusOK)
	var result dataset.Preview
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
