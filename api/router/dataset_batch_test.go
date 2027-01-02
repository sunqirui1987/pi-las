// 本文件以临时 PostgreSQL 和显式内存云对象验证批处理的权限、恢复和分页。
package router_test

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/datasetbatch"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
	"github.com/sunqirui1987/pi-las/api/testutil/greeting"
	"gorm.io/gorm"
)

const batchPath = "/internal/dataset-batches"

// TestDatasetBatchRecovery 验证回执隔离、过期租约、原运行接管及交付中断后复用文件。
func TestDatasetBatchRecovery(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := newManagedBucket(newEpisodeStorage(t))
	extra := operator.Registration{Definition: greeting.Definition(), Implementation: greeting.NewTask()}
	routes, pool, worker := assembleBatchRoutes(t, db, bucket, modelconnection.NewHTTPClient(), net.DefaultResolver, 1, extra)
	workflowRecording(t, db, routes)
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph = graph.Canvas{Edges: []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}}
	flow = updateCacheGraph(t, routes, flow)
	input := datasetbatch.Request{
		Name:     "分区交付",
		Root:     datasetRoot,
		Workflow: flow.ID,
		Revision: flow.Revision,
		Target:   "delivery",
	}
	body := testDatasetJSON(t, input)
	requireStatus(t, call(routes, "POST", batchPath, publicToken, consoleOrigin, "batch", body), 401)
	requireStatus(t, call(routes, "POST", batchPath, consoleToken, "https://other.test", "batch", body), 403)
	summary := workflowResponse[datasetbatch.Summary](t, call(routes, "POST", batchPath, consoleToken, consoleOrigin, "batch", body), 202)
	replay := workflowResponse[datasetbatch.Summary](t, call(routes, "POST", batchPath, consoleToken, consoleOrigin, "batch", body), 202)
	if replay.ID != summary.ID || summary.ID == "" {
		t.Fatal("重放未返回同一批次")
	}
	path := batchPath + "/" + summary.ID
	other := workflowOtherMember(t, db)
	requireStatus(t, accountCall(routes, "GET", path, other, "", ""), 404)
	read := func() datasetbatch.Page {
		return workflowResponse[datasetbatch.Page](t, call(routes, "GET", path, consoleToken, "", "", ""), 200)
	}
	var logs bytes.Buffer
	ctx := logging.WithLogger(t.Context(), logging.New(&logs))
	advance := func() {
		t.Helper()
		if ok, err := worker.Advance(ctx); err != nil || !ok {
			t.Fatalf("推进失败 %v，进度 %+v", err, read())
		}
	}
	for range 4 {
		advance()
	}
	page := read()
	if !page.Scanned || page.Total != 1 || page.Bytes < 1 || page.Episodes != 2 || len(page.Items) != 1 || page.Items[0].Phase != datasetbatch.Poll {
		t.Fatalf("分区未进入查询阶段 %+v", page)
	}
	runID := page.Items[0].RunID
	history := store.NewWorkflowRunRepository(store.NewDatabase(db))
	scope := flowrun.Scope{Workspace: domain.WorkspaceID, Subject: "alpha", Workflow: flow.ID}
	rows, err := history.List(ctx, scope)
	if err != nil || len(rows) != 1 || rows[0].ID != runID || len(rows[0].Snapshot) != 0 {
		t.Fatal("历史列表应保留回执且不加载运行快照", err)
	}
	runQueuedStep(t, t.Context(), pool)
	repo := store.NewBatchRepository(store.NewDatabase(db))
	stale, err := repo.Claim(t.Context())
	if err != nil || stale == nil {
		t.Fatal("未取得轮询租约", err)
	}
	if next, err := repo.Claim(t.Context()); err != nil || next != nil {
		t.Fatal("并发重复领取", err)
	}
	result := db.WithContext(t.Context()).Model(&entity.DatasetPartition{}).Where("workspace_id = ? AND batch_id = ? AND lease = ?", domain.WorkspaceID, summary.ID, stale.Part.Lease).Update("next_at", time.Now().Add(-time.Minute))
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatal("未模拟租约到期", result.Error)
	}
	routes, _, worker = assembleBatchRoutes(t, db, bucket, modelconnection.NewHTTPClient(), net.DefaultResolver, 1, extra)
	advance()
	if err := repo.Commit(t.Context(), stale, nil); err == nil {
		t.Fatal("旧租约覆盖新进度")
	}
	bucket.remaining = 1
	bucket.interrupt = true
	advance()
	failed := read()
	if failed.Failed != 1 || failed.Items[0].Phase != datasetbatch.Export || len(bucket.files) != 2 {
		t.Fatalf("没有保留部分交付 %+v", failed)
	}
	bucket.interrupt = false
	retry := `{"position":1}`
	request := httptest.NewRequest("POST", path+"/retry", strings.NewReader(retry))
	request.Header.Set("Authorization", "Bearer "+other)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "other")
	request.Header.Set("Origin", consoleOrigin)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	requireStatus(t, response, 409)
	requireStatus(t, call(routes, "POST", path+"/retry", consoleToken, consoleOrigin, "recover", retry), 202)
	advance()
	done := read()
	if done.Failed != 0 || done.Completed != 1 || done.Items[0].RunID != runID || runID == "" || len(bucket.files) <= 2 || done.Bytes != page.Bytes {
		t.Fatalf("恢复时丢失结果或重复计数 %+v", done)
	}
	logText := logs.String()
	for _, field := range []string{summary.ID, runID, "dataset.partition_committed", "dataset.partition_failed", "EXPORT", "CONFLICT"} {
		if !strings.Contains(logText, field) {
			t.Fatal("批次日志缺少操作、阶段或故障关联")
		}
	}
	for _, private := range []string{consoleToken, "raw/episodes/", "fixture-sk", "reviewed/", "视频引用测试"} {
		if strings.Contains(logText, private) {
			t.Fatal("批次日志泄露目录、凭证或样本")
		}
	}
}

// TestCatalogPagination 验证同一时刻与缺少历史时间的登记都可跨页续读，筛选覆盖全部登记。
func TestCatalogPagination(t *testing.T) {
	db := newMemberTestDatabase(t)
	routes := assembleTestRoutes(t, db, nil)
	var items []entity.Dataset
	at := time.Date(2026, 1, 1, 3, 0, 0, 123456000, time.UTC)
	for i := 101; i >= 0; i-- {
		name := fmt.Sprintf("Sample-%03d", i)
		items = append(items, entity.Dataset{
			WorkspaceID: domain.WorkspaceID,
			ID:          name,
			CreatedAt:   &at,
			Name:        name,
			Source:      "UNBOUND",
			Format:      entity.DatasetFormat,
		})
	}
	if err := db.WithContext(t.Context()).Create(&items).Error; err != nil {
		t.Fatal(err)
	}
	// 000 最新，101 至 050 同时创建，049 至 001 在旧版没有时间记录。
	rows := db.WithContext(t.Context()).Model(&entity.Dataset{}).Where("workspace_id = ?", domain.WorkspaceID)
	if err := rows.Session(&gorm.Session{}).Where("id = ?", "Sample-000").Update("created_at", at.Add(time.Microsecond)).Error; err != nil {
		t.Fatal(err)
	}
	if err := rows.Where("id BETWEEN ? AND ?", "Sample-001", "Sample-049").Update("created_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(routes, "GET", consoleDatasets+"?after=bad~id", consoleToken, "", "", ""), 400)
	get := func(query string) dataset.CatalogPage {
		return workflowResponse[dataset.CatalogPage](t, call(routes, "GET", consoleDatasets+"?"+query, consoleToken, "", "", ""), 200)
	}
	cursor := ""
	count := 0
	for _, n := range []int{50, 50, 2} {
		page := get("kind=unbound&after=" + url.QueryEscape(cursor))
		if len(page.Items) != n {
			t.Fatal("分页长度异常", len(page.Items))
		}
		for _, item := range page.Items {
			want := (102 - count) % 102
			if item.Name != fmt.Sprintf("Sample-%03d", want) || (item.CreatedAt == nil) != (count >= 53) {
				t.Fatal("顺序错误", item.Name)
			}
			count++
		}
		cursor = page.Next
	}
	if cursor != "" || len(get("q=sample-10").Items) != 2 || len(get("kind=ready").Items) != 0 {
		t.Fatal("筛选未覆盖整个目录")
	}
}

// batchBucket 模拟同一目录中的多份独立录制，正文读取仍由原夹具校验修订。
type batchBucket struct {
	// deliveryBucket 提供中断上传及回读。
	*deliveryBucket
	prefixes []string
}

// ListDirectories 仅返回预先指定的直接子目录。
func (b *batchBucket) ListDirectories(ctx context.Context, workspace string, loc storage.Location, marker string) (storage.DirectoryPage, error) {
	if err := b.AuthorizeRead(ctx, workspace, loc); err != nil {
		return storage.DirectoryPage{}, err
	}
	return storage.DirectoryPage{Prefixes: b.prefixes}, nil
}

// TestDatasetBatchConversion 验证单个坏目录不阻塞相邻录制，转换失败可以通过分区重试恢复。
func TestDatasetBatchConversion(t *testing.T) {
	db := newMemberTestDatabase(t)
	source := newEpisodeStorage(t)
	body, err := os.ReadFile("../service/dataset/internal/formats/testdata/one.mcap")
	if err != nil {
		t.Fatal(err)
	}
	source.bodies["raw/input/one.mcap"] = body
	bucket := &batchBucket{
		deliveryBucket: newManagedBucket(storageFromBodies(source.bodies)),
		prefixes:       []string{"raw/invalid/", "raw/input/", "raw/episodes/"},
	}
	routes, _, worker := assembleBatchRoutes(t, db, bucket, modelconnection.NewHTTPClient(), net.DefaultResolver, 1)
	workflowRecording(t, db, routes)
	request := testDatasetJSON(t, datasetbatch.Request{Name: "混合格式", Root: datasetRoot})
	created := workflowResponse[datasetbatch.Summary](t, call(routes, "POST", batchPath, consoleToken, consoleOrigin, "mixed", request), 202)
	path := batchPath + "/" + created.ID
	read := func() datasetbatch.Page {
		return workflowResponse[datasetbatch.Page](t, call(routes, "GET", path, consoleToken, "", "", ""), 200)
	}
	advance := func() {
		t.Helper()
		if ok, err := worker.Advance(t.Context()); err != nil || !ok {
			t.Fatalf("推进失败 %v %+v", err, read())
		}
	}
	for range 4 {
		advance()
	}
	// 空的就绪页也要能感知匹配的转换，不应轮询其他搜索结果。
	ready := func(search string) dataset.CatalogPage {
		t.Helper()
		path := consoleDatasets + "?kind=ready&q=" + url.QueryEscape(search)
		return workflowResponse[dataset.CatalogPage](t, call(routes, "GET", path, consoleToken, "", "", ""), 200)
	}
	name := "混合格式-" + created.ID + "-2"
	if page := ready(name); !page.Pending || len(page.Items) != 0 || ready("不匹配").Pending {
		t.Fatal("未正确区分待转换和已就绪的登记")
	}
	database := store.NewDatabase(db)
	datasets := dataset.NewDatasetService(store.NewDatasetRepository(database), bucket, bucket, nil)
	conversions := dataset.NewConversionWorker(datasets, account.NewAccountService(store.NewAccountRepository(database)))
	bucket.remaining = 1
	bucket.interrupt = true
	if ok, err := conversions.ConvertNext(t.Context()); err != nil || !ok {
		t.Fatal("未领取任务", err)
	}
	advance()
	page := read()
	if page.Total != 3 || page.Completed != 1 || page.Failed != 2 || page.Items[1].Failure != "CONVERSION_FAILED" {
		t.Fatalf("分区未独立结算 %+v", page)
	}
	bucket.interrupt = false
	requireStatus(t, call(routes, "POST", path+"/retry", consoleToken, consoleOrigin, "retry", `{"position":2}`), 202)
	if ok, err := conversions.ConvertNext(t.Context()); err != nil || !ok {
		t.Fatal("未恢复转换", err)
	}
	advance()
	failures := workflowResponse[datasetbatch.Page](t, call(routes, "GET", path+"?failed=1", consoleToken, "", "", ""), 200)
	if len(failures.Items) != 1 || failures.Items[0].Folder != "invalid/" {
		t.Fatal("失败筛选未定位到异常子目录")
	}
	if page := ready(name); page.Pending || len(page.Items) != 1 {
		t.Fatal("转换完成后就绪列表未更新")
	}
	done := read()
	if done.Completed != 2 || done.Failed != 1 || done.Episodes != 3 || done.Bytes != page.Bytes || done.Items[1].DatasetID != page.Items[1].DatasetID {
		t.Fatalf("转换恢复汇总错误 %+v", done)
	}
}

// TestDatasetBatchVideoLimit 拒绝预览与交付均无法读取的超大视频分片。
func TestDatasetBatchVideoLimit(t *testing.T) {
	db := newMemberTestDatabase(t)
	source := newEpisodeStorage(t)
	for i := range source.objects {
		if strings.HasSuffix(source.objects[i].Key, ".mp4") {
			source.objects[i].Size = 129 << 20
		}
	}
	routes := assembleTestRoutes(t, db, source)
	loc := datasetRoot
	loc.Prefix += "episodes/"
	form := testDatasetJSON(t, directoryCheckForm{Location: loc})
	response := call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", form)
	requireStatus(t, response, 422)
	if !strings.Contains(response.Body.String(), "DATASET_LIMIT") {
		t.Fatal("未在登记前报告视频大小限制")
	}
}

// TestDatasetBatchWorkflowQueue 同一工作流的第二个分区必须等候，不得复用第一个运行。
func TestDatasetBatchWorkflowQueue(t *testing.T) {
	db := newMemberTestDatabase(t)
	source := newEpisodeStorage(t)
	bodies := make(map[string][]byte)
	for key, body := range source.bodies {
		bodies[key] = body
		bodies[strings.Replace(key, "raw/episodes/", "raw/other/", 1)] = body
	}
	bucket := &batchBucket{
		deliveryBucket: newManagedBucket(storageFromBodies(bodies)),
		prefixes:       []string{"raw/episodes/", "raw/other/"},
	}
	extra := operator.Registration{Definition: greeting.Definition(), Implementation: greeting.NewTask()}
	routes, pool, worker := assembleBatchRoutes(t, db, bucket, modelconnection.NewHTTPClient(), net.DefaultResolver, 1, extra)
	workflowRecording(t, db, routes)
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph = graph.Canvas{Edges: []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}}
	flow = updateCacheGraph(t, routes, flow)
	body := testDatasetJSON(t, datasetbatch.Request{
		Name:     "顺序运行",
		Root:     datasetRoot,
		Workflow: flow.ID,
		Revision: flow.Revision,
	})
	batch := workflowResponse[datasetbatch.Summary](t, call(routes, "POST", batchPath, consoleToken, consoleOrigin, "queue", body), 202)
	read := func() datasetbatch.Page {
		return workflowResponse[datasetbatch.Page](t, call(routes, "GET", batchPath+"/"+batch.ID, consoleToken, "", "", ""), 200)
	}
	advance := func() {
		t.Helper()
		if ok, err := worker.Advance(t.Context()); err != nil || !ok {
			t.Fatalf("分区推进失败 %v %+v", err, read())
		}
	}
	for range 5 {
		advance()
	}
	waiting := read()
	if waiting.Failed != 0 || len(waiting.Items) != 2 || waiting.Items[0].RunID == "" || waiting.Items[1].RunID != "" || waiting.Items[1].Phase != datasetbatch.Submit {
		t.Fatalf("在途运行未正确排队 %+v", waiting)
	}
	runQueuedStep(t, t.Context(), pool)
	advance()
	// 显式推进轮询时刻，测试不等待真实五秒。
	updated := db.WithContext(t.Context()).Model(&entity.DatasetPartition{}).
		Where("workspace_id = ? AND batch_id = ? AND position = 2 AND phase = ? AND lease = ''", domain.WorkspaceID, batch.ID, datasetbatch.Submit).
		Update("next_at", time.Now().Add(-time.Minute))
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatal("未找到排队分区", updated.Error)
	}
	advance()
	runQueuedStep(t, t.Context(), pool)
	advance()
	done := read()
	if done.Completed != 2 || done.Items[0].RunID == done.Items[1].RunID || done.Items[0].ResultID == done.Items[1].ResultID {
		t.Fatalf("相邻分区未分别发布 %+v", done)
	}
}

// TestDatasetBatchRebind 在载入定义时插入一次共享目录换绑。
func TestDatasetBatchRebind(t *testing.T) {
	db := newMemberTestDatabase(t)
	b := twoBatchStorage(t)
	extra := operator.Registration{Definition: greeting.Definition(), Implementation: greeting.NewTask()}
	routes, _, worker := assembleBatchRoutes(t, db, b, modelconnection.NewHTTPClient(), net.DefaultResolver, 1, extra)
	workflowRecording(t, db, routes)
	flow := saveFixtureWorkflow(t, routes)
	flow.Graph = graph.Canvas{Edges: []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}}}
	flow = updateCacheGraph(t, routes, flow)
	body := testDatasetJSON(t, datasetbatch.Request{Name: "分区", Root: datasetRoot, Workflow: flow.ID, Revision: flow.Revision})
	batch := workflowResponse[datasetbatch.Summary](t, call(routes, "POST", batchPath, consoleToken, consoleOrigin, "batch", body), 202)
	read := func() datasetbatch.Page {
		return workflowResponse[datasetbatch.Page](t, call(routes, "GET", batchPath+"/"+batch.ID, consoleToken, "", "", ""), 200)
	}
	advance := func() {
		if ok, err := worker.Advance(t.Context()); err != nil || !ok {
			t.Fatalf("未推进 %v", err)
		}
	}
	for range 3 {
		advance()
	}
	part := read().Items[0]
	if part.Phase != datasetbatch.Submit {
		t.Fatal("未到受理阶段")
	}
	old := datasetRoot
	old.Prefix += "episodes/"
	next := datasetRoot
	next.Prefix += "second/"
	check := call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", testDatasetJSON(t, directoryCheckForm{Location: next}))
	revision := workflowResponse[dataset.DirectoryCheck](t, check, 200).Revision
	edit := dataset.Edit{
		Metadata: dataset.Metadata{Name: "已切换"},
		Directory: &dataset.DirectoryEdit{
			Previous:         old,
			DirectoryBinding: dataset.DirectoryBinding{Location: next, Revision: revision},
		},
	}
	// 固定换绑时刻，分区已领取、工作流尚未读取实际录制。
	changed := false
	if err := db.Callback().Query().After("gorm:query").Register("test:rebind", func(q *gorm.DB) {
		if changed || q.Statement.Table != "pilas_workflow_definitions" {
			return
		}
		changed = true
		requireStatus(t, call(routes, "PATCH", consoleDatasets+"/"+part.DatasetID, consoleToken, consoleOrigin, "change", testDatasetJSON(t, edit)), 200)
	}); err != nil {
		t.Fatal(err)
	}
	advance()
	if !changed {
		t.Fatal("未触发换绑")
	}
	page := read()
	if page.Failed != 1 || page.Items[0].Failure != "INPUT_REVISION_CHANGED" || page.Items[0].RunID != "" {
		t.Fatalf("换绑后仍受理了其他录制 %+v", page)
	}
}

// TestDatasetBatchScanRetry 检查扫描失败后的可领取工作和进度。
func TestDatasetBatchScanRetry(t *testing.T) {
	db := newMemberTestDatabase(t)
	b := newManagedBucket(newEpisodeStorage(t))
	routes, _, worker := assembleBatchRoutes(t, db, b, modelconnection.NewHTTPClient(), net.DefaultResolver, 1)
	workflowRecording(t, db, routes)
	body := testDatasetJSON(t, datasetbatch.Request{Name: "读取失败", Root: datasetRoot})
	batch := workflowResponse[datasetbatch.Summary](t, call(routes, "POST", batchPath, consoleToken, consoleOrigin, "batch", body), 202)
	b.revoked.Store(true)
	if ok, err := worker.Advance(t.Context()); err != nil || !ok {
		t.Fatalf("未推进 %v", err)
	}
	ok, err := worker.Advance(t.Context())
	page := workflowResponse[datasetbatch.Page](t, call(routes, "GET", batchPath+"/"+batch.ID, consoleToken, "", "", ""), 200)
	if err != nil || ok || page.ScanFailure != "NO_ALLOWED_ROUTE" || page.Failed != 0 || page.Scanned || page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("扫描失败污染了录制统计 %+v %v", page, err)
	}
	b.revoked.Store(false)
	path := batchPath + "/" + batch.ID
	requireStatus(t, call(routes, "POST", path+"/retry", consoleToken, consoleOrigin, "retry", `{"position":0}`), 202)
	// 恢复后读取第一页、登记录制并读完空尾页。
	for range 3 {
		if ok, err := worker.Advance(t.Context()); err != nil || !ok {
			t.Fatal("未恢复扫描", err)
		}
	}
	page = workflowResponse[datasetbatch.Page](t, call(routes, "GET", path, consoleToken, "", "", ""), 200)
	if !page.Scanned || page.ScanFailure != "" || page.Total != 1 || page.Failed != 0 {
		t.Fatalf("扫描恢复后统计错误 %+v", page)
	}
}
