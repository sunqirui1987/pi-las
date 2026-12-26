// 本文件以显式模拟的对象存储和真实 SDK 验证整批交付。
package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/kodo"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/store"
	"gorm.io/gorm"
)

// sharedVideoStorage 创建带三帧真实 MP4 的共享分片，供交付工具验证两个 Episode 的时间边界。
func sharedVideoStorage(t *testing.T) (*datasetStorage, string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("需要 FFmpeg 创建真实交付视频夹具")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "shared.mp4")
	command := exec.CommandContext(
		ctx,
		ffmpeg,
		"-hide_banner",
		"-nostdin",
		"-loglevel",
		"error",
		"-f",
		"lavfi",
		"-i",
		"color=gray:size=48x48:rate=10:duration=0.3",
		"-c:v",
		"mpeg4",
		path,
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("创建交付视频夹具失败：%v %s", err, output)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	storage := newEpisodeStorage(t)
	key := "raw/episodes/videos/cam/chunk-000/file-000.mp4"
	storage.bodies[key] = body
	for index := range storage.objects {
		if storage.objects[index].Key != key {
			continue
		}
		storage.objects[index].Hash = fmt.Sprintf("%x", sha256.Sum256(body))
		storage.objects[index].Size = int64(len(body))
	}
	return storage, key
}

// Put 模拟授权范围内的仅新增对象，保存原始字节供独立校验。
func (s *datasetStorage) Put(ctx context.Context, owner string, loc kodo.Location, key string, body []byte) (kodo.Object, error) {
	if err := s.AuthorizeRead(ctx, owner, loc); err != nil {
		return kodo.Object{}, err
	}
	if !strings.HasPrefix(key, loc.Prefix) || s.bodies[key] != nil {
		return kodo.Object{}, errors.New("禁止覆盖或越界写入")
	}
	obj := kodo.Object{Key: key, Hash: fmt.Sprintf("%x", sha256.Sum256(body)), Size: int64(len(body)), PutTime: 1}
	s.bodies[key] = bytes.Clone(body)
	s.objects = append(s.objects, obj)
	return obj, nil
}

// seedRelease 模拟切换前已写入的源目录和排队记录，不经过新增入口。
func seedRelease(t *testing.T, db *gorm.DB, repo *store.DatasetRepository, objects *datasetStorage, name string, plan workflow.DeliveryPlan) string {
	t.Helper()
	loc := datasetRoot
	loc.Prefix += name + "/source/"
	var sources []kodo.Object
	for path, data := range objects.bodies {
		relative, ok := strings.CutPrefix(path, "raw/episodes/")
		if !ok {
			continue
		}
		obj, err := objects.Put(t.Context(), domain.WorkspaceID, loc, loc.Prefix+relative, data)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, obj)
	}
	item := dataset.Dataset{ID: "ds_" + name, Name: name, Format: dataset.LeRobotV3, Location: loc}
	if err := repo.InsertDataset(t.Context(), domain.WorkspaceID, item); err != nil {
		t.Fatal(err)
	}
	rawPlan, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	rawSources, err := json.Marshal(sources)
	if err != nil {
		t.Fatal(err)
	}
	row := entity.Release{Project: domain.WorkspaceID, DatasetID: item.ID, Plan: rawPlan, Sources: rawSources, Status: "QUEUED", Stage: "SOURCE"}
	if err := db.WithContext(t.Context()).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return consoleDatasets + "/" + item.ID + "/release"
}

// TestRelease 验证历史批次恢复、共享分片、真实加载器、冻结和篡改拒绝。
func TestRelease(t *testing.T) {
	db := newMemberTestDatabase(t)
	objects, video := sharedVideoStorage(t)
	routes := assembleTestRoutes(t, db, objects)
	database := store.NewDatabase(db)
	repo := store.NewDatasetRepository(database)
	worker := dataset.NewReleaseService(
		dataset.NewDatasetService(repo, objects),
		repo,
		objects,
	)
	url := seedRelease(t, db, repo, objects, "recording", workflow.DefaultDelivery())
	get := func(path string) *httptest.ResponseRecorder {
		return call(routes, http.MethodGet, url+path, consoleToken, "", "", "")
	}
	run := func() dataset.ReleaseView {
		t.Helper()
		if err := worker.ProcessNext(t.Context()); err != nil {
			t.Fatal(err)
		}
		response := get("")
		requireStatus(t, response, http.StatusOK)
		var view dataset.ReleaseView
		if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	// 模拟网关领取后意外退出，禁止在租约期内重领。
	old, err := repo.ClaimRelease(t.Context())
	if err != nil || old == nil {
		t.Fatal("未领取上传任务")
	}
	if another, err := repo.ClaimRelease(t.Context()); err != nil || another != nil {
		t.Fatal("未过期任务不应被重领")
	}
	if other, err := repo.Release(t.Context(), "beta", old.DatasetID); err != nil || other != nil {
		t.Fatal("另一账号不能读取交付任务")
	}
	expired := db.WithContext(t.Context()).Model(&entity.Release{}).
		Where("project=? AND dataset_id=? AND lease=?", old.Project, old.DatasetID, old.Lease).
		Update("lease_until", time.Now().Add(-time.Minute))
	if expired.Error != nil || expired.RowsAffected != 1 {
		t.Fatal("无法模拟租约失效")
	}
	view := run()
	if err := repo.SaveRelease(t.Context(), *old); err == nil {
		t.Fatal("过期执行器不能覆盖结果")
	}
	if view.Status != "READY" || len(view.Digest) != 64 {
		t.Fatalf("未通过处理：%s / %s", view.Status, view.Stage)
	}
	var report struct {
		SDK      string `json:"sdk"`
		Episodes []struct {
			Source int     `json:"source_index"`
			Frames int     `json:"frames"`
			RMS    float64 `json:"action_rms"`
		} `json:"episodes"`
	}
	if err := json.Unmarshal(view.Report, &report); err != nil || report.SDK != "0.4.4" || len(report.Episodes) != 2 {
		t.Fatal("缺少真实 SDK 版本和逐条特征")
	}
	if report.Episodes[0].Frames != 1 || report.Episodes[1].Frames != 2 || report.Episodes[1].RMS < 1.58 || report.Episodes[1].RMS > 1.59 {
		t.Fatal("共享分片特征与录制边界不一致")
	}
	requireStatus(t, get("/download"), http.StatusConflict)
	freeze := func(key, digest string) *httptest.ResponseRecorder {
		return call(routes, http.MethodPost, url+"/freeze", consoleToken, consoleOrigin, key, fmt.Sprintf(`{"sha256":%q}`, digest))
	}
	requireStatus(t, freeze("wrong", "wrong"), http.StatusConflict)
	requireStatus(t, freeze("confirm", view.Digest), http.StatusOK)
	requireStatus(t, freeze("confirm", view.Digest), http.StatusOK)
	requireStatus(t, freeze("again", view.Digest), http.StatusConflict)
	result := get("/download")
	requireStatus(t, result, http.StatusOK)
	if fmt.Sprintf("%x", sha256.Sum256(result.Body.Bytes())) != view.Digest {
		t.Fatal("冻结摘要与包不符")
	}
	for path := range objects.bodies {
		if strings.HasSuffix(path, ".tar") {
			objects.bodies[path][0] ^= 1
		}
	}
	if get("/download").Code == http.StatusOK {
		t.Fatal("篡改后仍可下载")
	}
	reviewPlan := workflow.DefaultDelivery()
	reviewPlan.Steps[3] = "pi.face_mask"
	reviewPlan.Steps[6] = "pi.review"
	reviewPlan.Steps = append(reviewPlan.Steps, "pi.deliver")
	reviewPlan.Human = true
	reviewPlan.Faces = true
	reviewPlan.MinFrames = 2
	url = seedRelease(t, db, repo, objects, "reviewed", reviewPlan)
	pending := run()
	if pending.Status != "REVIEW" || pending.Revision == "" || !bytes.Contains(pending.Candidate, []byte("jpeg")) {
		t.Fatalf("没有待复核证据：%s / %s", pending.Status, pending.Stage)
	}
	requireStatus(t, freeze("early", view.Digest), http.StatusConflict)
	decide := func(key, revision, first string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"action":"REVIEW","revision":%q,"decisions":[%q,"ACCEPT"]}`, revision, first)
		return call(routes, "POST", url+"/review", consoleToken, consoleOrigin, key, body)
	}
	requireStatus(t, decide("stale", "stale", "REJECT"), http.StatusConflict)
	requireStatus(t, decide("override", pending.Revision, "ACCEPT"), http.StatusBadRequest)
	requireStatus(t, decide("review", pending.Revision, "REJECT"), http.StatusAccepted)
	requireStatus(t, decide("review", pending.Revision, "REJECT"), http.StatusAccepted)
	requireStatus(t, decide("late", pending.Revision, "REJECT"), http.StatusConflict)
	subset := run()
	if subset.Status != "READY" || len(subset.Candidate) != 0 || json.Unmarshal(subset.Report, &report) != nil || len(report.Episodes) != 1 || report.Episodes[0].Frames != 2 || report.Episodes[0].Source != 1 {
		t.Fatalf("未按共享分片边界导出第二条：%s / %s", subset.Status, subset.Stage)
	}
	requireStatus(t, freeze("subset", subset.Digest), http.StatusOK)
	requireStatus(t, get("/download"), http.StatusOK)
	objects.bodies[video] = []byte("损坏视频")
	url = seedRelease(t, db, repo, objects, "bad-recording", workflow.DefaultDelivery())
	failed := run()
	if failed.Status != "FAILED" || failed.Stage != "QUALITY" || failed.Digest != "" {
		t.Fatalf("损坏视频未被质检拦截：%s / %s", failed.Status, failed.Stage)
	}
	requireStatus(t, freeze("bad-confirm", view.Digest), http.StatusConflict)
}
