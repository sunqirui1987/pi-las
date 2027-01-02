// 本文件使用独立 PostgreSQL schema 验证录制去重、任务接管及产物原子发布。
package router_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/store"
)

// TestConversionLease 验证并发只领取一次，失效持有者不能覆盖接管者，失败事务不留下半套文件。
func TestConversionLease(t *testing.T) {
	db := newMemberTestDatabase(t)
	database := store.NewDatabase(db)
	repo := store.NewDatasetRepository(database)
	source := newEpisodeStorage(t)
	raw, err := os.ReadFile("../service/dataset/internal/formats/testdata/one.mcap")
	if err != nil {
		t.Fatal(err)
	}
	source.bodies["raw/input/one.mcap"] = raw
	source = storageFromBodies(source.bodies)
	bucket := newManagedBucket(source)
	routes, _ := workflowFixture(t, db, bucket)
	workflowRecording(t, db, routes)
	ctx := auth.WithIdentity(t.Context(), auth.Identity{Subject: "alpha", WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession})
	service := dataset.NewDatasetService(repo, source, bucket, nil)
	root := datasetRoot
	root.Prefix += "input/"
	report, err := service.CheckDirectory(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, name := range []string{"甲", "乙"} {
		prepared, err := service.PrepareImport(ctx, dataset.DirectoryImport{Name: name, Location: &root, Revision: report.Revision})
		if err != nil {
			t.Fatal(err)
		}
		if err := database.Transaction(ctx, func(tx context.Context) error {
			id, err := service.CommitImport(tx, prepared)
			ids = append(ids, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().UTC().Add(-time.Minute)
	jobs := make(chan *dataset.ConversionJob, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			job, err := repo.ClaimConversion(ctx, domain.WorkspaceID, start, start.Add(time.Second))
			if err != nil {
				t.Error(err)
			}
			if job != nil {
				jobs <- job
			}
		})
	}
	wg.Wait()
	if len(jobs) != 1 {
		t.Fatal("同一录制重复领取或未成功领取")
	}
	expired := <-jobs
	now := time.Now().UTC()
	job, err := repo.ClaimConversion(ctx, domain.WorkspaceID, now, now.Add(time.Minute))
	if err != nil || job == nil || job.Attempt != 2 || job.Lease == expired.Lease {
		t.Fatal("过期任务未被重新领取")
	}
	if err := repo.FinishConversion(ctx, *expired, nil, "过期"); err == nil {
		t.Fatal("旧持有者覆盖了当前领取者")
	}
	if err := repo.FinishConversion(ctx, *job, map[string]entity.CloudFile{"meta/info.json": {}}, ""); err == nil {
		t.Fatal("空文件不应提交")
	}
	var task entity.ConversionTask
	if err := db.WithContext(ctx).Where("workspace_id = ? AND revision = ?", job.Workspace, job.Revision).Take(&task).Error; err != nil || task.State != dataset.Running {
		t.Fatal("文件写入失败时未回滚就绪状态")
	}
	root.Artifact = job.Revision
	if _, err := repo.ConversionFiles(ctx, job.Workspace, root); err == nil {
		t.Fatal("失败事务暴露了部分文件")
	}
	if err := repo.FinishConversion(ctx, *job, nil, "模拟临时故障"); err != nil {
		t.Fatal(err)
	}
	var item entity.Dataset
	if err := db.WithContext(ctx).Where("workspace_id = ? AND artifact_id = ?", job.Workspace, job.Revision).Take(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Transaction(ctx, func(tx context.Context) error {
		return service.RetryConversion(tx, item.ID, job.Revision)
	}); err != nil {
		t.Fatal(err)
	}
	worker := dataset.NewConversionWorker(service, account.NewAccountService(store.NewAccountRepository(database)))
	// 两个文件上传成功后中断，只有云端有暂存对象，数据库不应暴露半套目录。
	bucket.remaining = 2
	bucket.interrupt = true
	if ok, err := worker.ConvertNext(ctx); err != nil || !ok || len(bucket.files) != 2 {
		t.Fatal("未模拟部分上传")
	}
	if _, err := repo.ConversionFiles(ctx, job.Workspace, root); err == nil {
		t.Fatal("上传中断后不应发布索引")
	}
	if err := database.Transaction(ctx, func(tx context.Context) error {
		return service.RetryConversion(tx, item.ID, job.Revision)
	}); err != nil {
		t.Fatal(err)
	}
	bucket.interrupt = false
	if ok, err := worker.ConvertNext(ctx); err != nil || !ok {
		t.Fatal("重试任务未执行")
	}
	if _, err := repo.ConversionFiles(ctx, job.Workspace, root); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ConversionFiles(ctx, "other", root); err == nil {
		t.Fatal("工作台不能交叉读取转换产物")
	}
	if ok, err := worker.ConvertNext(ctx); ok || err != nil {
		t.Fatal("同一修订被重复执行")
	}
	// 就绪后不再访问原件，但每次预览仍须确认当前的目录授权。
	path := consoleDatasets + "/" + ids[0] + "/preview"
	source.offline.Store(true)
	requireStatus(t, call(routes, "GET", path, consoleToken, "", "", ""), 200)
	source.revoked.Store(true)
	requireStatus(t, call(routes, "GET", path, consoleToken, "", "", ""), 403)
	source.revoked.Store(false)
	for index, id := range ids {
		if err := service.Delete(ctx, id); err != nil {
			t.Fatal(err)
		}
		var n int64
		if err := db.WithContext(ctx).Model(&entity.DatasetFile{}).Where("workspace_id = ? AND revision = ?", job.Workspace, job.Revision).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if (index == 0) != (n > 0) {
			t.Fatal("共享产物只能在最后一个引用释放时回收")
		}
	}
}

// TestInvalidFrameFile 截断轨迹不可登记，替换统计文件必须废止旧样本修订。
func TestInvalidFrameFile(t *testing.T) {
	db := newMemberTestDatabase(t)
	source := newEpisodeStorage(t)
	const key = "raw/episodes/meta/stats.json"
	source.bodies[key] = []byte(`{"mean":[1]}`)
	source = storageFromBodies(source.bodies)
	bucket := newManagedBucket(source)
	routes, _ := workflowFixture(t, db, bucket)
	id := workflowRecording(t, db, routes)
	old := resultPreview(t, routes, id).Samples[0]
	for i, obj := range source.objects {
		if obj.Key == key {
			source.objects[i].PutTime++
			source.bodies[key] = []byte(`{"mean":[9]}`)
		}
	}
	current := resultPreview(t, routes, id).Samples[0]
	if old.Revision == current.Revision {
		t.Fatal("统计文件未计入样本修订")
	}
	path := consoleDatasets + "/" + id + "/preview/trajectory?episode=0&start=0&input_revision=" + current.Revision
	requireStatus(t, call(routes, "GET", path, consoleToken, "", "", ""), 200)
	source.bodies["raw/episodes/"+framePath] = []byte("truncated")
	bad := storageFromBodies(source.bodies)
	router, _ := workflowFixture(t, db, bad)
	root := datasetRoot
	root.Prefix += "episodes/"
	check := testDatasetJSON(t, directoryCheckForm{Location: root})
	requireStatus(t, call(router, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", check), 400)
}
