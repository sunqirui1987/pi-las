// 本文件验证待绑定数据集的生命周期；使用真实 PostgreSQL 和显式模拟的 Kodo。
package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// TestConsoleDatasetBinding 验证离线创建、失败后保持待绑定及并发绑定只成功一次。
func TestConsoleDatasetBinding(t *testing.T) {
	db := newMemberTestDatabase(t)
	loc := datasetRoot
	loc.Prefix += "project1/"
	storage := localRecordingStorage(t, loc, "project1")
	routes := assembleTestRoutes(t, db, storage)
	name := "待放入录制"
	input := testDatasetJSON(t, dataset.DirectoryImport{Name: name, Format: dataset.LeRobotV3})
	storage.offline.Store(true)
	created := call(routes, http.MethodPost, consoleDatasets, consoleToken, consoleOrigin, "create-unbound", input)
	requireStatus(t, created, http.StatusCreated)
	replay := call(routes, http.MethodPost, consoleDatasets, consoleToken, consoleOrigin, "create-unbound", input)
	requireStatus(t, replay, http.StatusCreated)
	if replay.Body.String() != created.Body.String() || storage.listed.Load() != 0 {
		t.Fatal("创建和重放必须与云存储无关，且返回同一记录")
	}
	var receipt struct {
		ID string `json:"dataset_id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &receipt); err != nil || receipt.ID == "" {
		t.Fatalf("缺少创建回执: %v", err)
	}
	detailPath := consoleDatasets + "/" + receipt.ID
	readDetail := func() dataset.Dataset {
		t.Helper()
		detail := call(routes, http.MethodGet, detailPath, consoleToken, "", "", "")
		requireStatus(t, detail, http.StatusOK)
		var item dataset.Dataset
		if err := json.Unmarshal(detail.Body.Bytes(), &item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	if item := readDetail(); item.Source != dataset.SourceUnbound || item.Location.Prefix != "" || item.Episodes != nil {
		t.Fatal("待绑定记录不能提前持有位置或 Episode 数量")
	}
	requireStatus(t, call(routes, http.MethodGet, detailPath+"/preview", consoleToken, "", "", ""), http.StatusConflict)
	storage.offline.Store(false)

	checkInput := testDatasetJSON(t, dataset.Registration{Format: dataset.LeRobotV3, Location: &loc})
	check := call(routes, http.MethodPost, consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", checkInput)
	requireStatus(t, check, http.StatusOK)
	var checked dataset.DirectoryCheck
	if err := json.Unmarshal(check.Body.Bytes(), &checked); err != nil || checked.Revision == "" {
		t.Fatalf("缺少预检修订: %v", err)
	}
	binding := dataset.DirectoryBinding{Location: loc, Revision: checked.Revision}
	outOfScope := binding
	outOfScope.Location.Prefix = "outside/episodes/"
	bind := func(key, payload string) *httptest.ResponseRecorder {
		return call(routes, http.MethodPost, detailPath+"/binding", consoleToken, consoleOrigin, key, payload)
	}
	requireStatus(t, bind("outside", testDatasetJSON(t, outOfScope)), http.StatusForbidden)
	payload := testDatasetJSON(t, binding)
	storage.objects[0].PutTime++
	requireStatus(t, bind("bind-a", payload), http.StatusConflict)
	if readDetail().Source != dataset.SourceUnbound {
		t.Fatal("目录已经变化时应保留待绑定状态")
	}
	storage.objects[0].PutTime--

	// 不同幂等键绕过回执去重，由数据库的状态条件保证只提交一次绑定。
	type attempt struct {
		key      string
		response *httptest.ResponseRecorder
	}
	start := make(chan struct{})
	results := make(chan attempt, 2)
	for _, key := range []string{"bind-a", "bind-b"} {
		go func() {
			<-start
			results <- attempt{key: key, response: bind(key, payload)}
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.response.Code != http.StatusOK {
		first, second = second, first
	}
	requireStatus(t, first.response, http.StatusOK)
	requireStatus(t, second.response, http.StatusConflict)
	item := readDetail()
	if item.Source != dataset.SourceKodo || item.Name != name || item.Location != loc || item.Episodes == nil || *item.Episodes != 2 {
		t.Fatal("同一数据集应保留名称，绑定原目录和校验后的 Episode 数量")
	}
	preview := call(routes, http.MethodGet, detailPath+"/preview", consoleToken, "", "", "")
	requireStatus(t, preview, http.StatusOK)
	var samples dataset.Preview
	if err := json.Unmarshal(preview.Body.Bytes(), &samples); err != nil || len(samples.Samples) != 2 {
		t.Fatalf("本地录制夹具应预览两条 Episode: %v", err)
	}
	for index, sample := range samples.Samples {
		episode := sample.Episode
		if episode.Index != int64(index) || episode.FPS != 10 || len(episode.Cameras) != 2 || sample.Revision == "" {
			t.Fatalf("Episode %d 缺少双相机索引或输入修订", index)
		}
		if episode.Cameras[0].Key != "observation.images.front" || episode.Cameras[1].Key != "observation.images.wrist" {
			t.Fatal("相机键必须来自源录制索引")
		}
	}
	storage.offline.Store(true)
	boundReplay := bind(first.key, payload)
	requireStatus(t, boundReplay, http.StatusOK)
	if boundReplay.Body.String() != first.response.Body.String() {
		t.Fatal("绑定重放必须返回原回执")
	}
	requireStatus(t, bind("bind-again", payload), http.StatusConflict)
	storage.revoked.Store(true)
	requireStatus(t, call(routes, http.MethodGet, detailPath+"/preview", consoleToken, "", "", ""), http.StatusForbidden)
	requireStatus(t, bind(first.key, payload), http.StatusForbidden)
}

// localRecordingStorage 将可下载的本地样例原样映射到测试授权前缀。
func localRecordingStorage(t *testing.T, location kodo.Location, name string) *datasetStorage {
	t.Helper()
	source := filepath.Join("..", "..", "data", "input", name)
	storage := &datasetStorage{bodies: make(map[string][]byte)}
	err := filepath.WalkDir(source, func(file string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(source, file)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		key := location.Prefix + filepath.ToSlash(relative)
		storage.bodies[key] = body
		storage.objects = append(storage.objects, kodo.Object{Key: key, Hash: "fixture", Size: int64(len(body)), PutTime: 1})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return storage
}

// testDatasetJSON 将测试输入编码成真实控制台请求。
func testDatasetJSON(t *testing.T, value any) string {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
