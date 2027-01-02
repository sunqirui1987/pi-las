//go:build cloudtest

// 本文件仅在显式启用云端验收时运行，使用隔离的工作台和随机结果前缀，只上传合成的测力数据和仓库内的小型录制夹具。
package router_test

import (
	"encoding/json"
	"flag"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/capture"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/datasetbatch"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/storage/kodo"
	"github.com/sunqirui1987/pi-las/api/store"
	"gopkg.in/yaml.v3"
)

// cloudConfig 仅由显式云端测试读取，路径由运行者指定，凭证不进入命令行。
var cloudConfig = flag.String("cloud-config", "", "七牛测试结果目录的私有 YAML 文件路径")

// TestCloudStorage 通过真实七牛 S3 核验封存下载、后台转换、重建服务后的预览和云端回读。
func TestCloudStorage(t *testing.T) {
	db := newMemberTestDatabase(t)
	ctx := t.Context()
	if *cloudConfig == "" {
		t.Fatal("请通过 -cloud-config 指定七牛测试配置文件")
	}
	data, err := os.ReadFile(*cloudConfig)
	if err != nil {
		t.Fatal("读取验收配置失败")
	}
	var cfg struct {
		Result struct {
			Bucket   string
			Prefix   string
			Endpoint string `yaml:"s3_endpoint"`
			Access   string `yaml:"access_key"`
			Secret   string `yaml:"secret_key"`
		}
	}
	if yaml.Unmarshal(data, &cfg) != nil {
		t.Fatal("解析验收结果目录失败")
	}
	b := cfg.Result
	if !strings.HasSuffix(b.Prefix, "/") {
		t.Fatal("需要明确的结果目录")
	}
	trial := domain.ID("check_")
	grant := kodo.Connection{
		WorkspaceID: domain.WorkspaceID,
		Location: storage.Location{
			ConnectionID: "cloud_check",
			Bucket:       b.Bucket,
			Prefix:       b.Prefix + trial + "/",
		},
		Purpose:    storage.Result,
		AccessKey:  b.Access,
		SecretKey:  b.Secret,
		S3Endpoint: b.Endpoint,
	}
	if grant.ValidateLocation() != nil {
		t.Fatal("结果目录配置无效")
	}
	database := store.NewDatabase(db)
	grants, err := store.NewKodoRepository(database, []byte(testKodoKey))
	if err != nil || grants.Save(ctx, grant, true) != nil {
		t.Fatal("初始化测试授权失败")
	}
	t.Log("云端验收编号", trial)
	source := newEpisodeStorage(t)
	raw, err := os.ReadFile("../service/dataset/internal/formats/testdata/one.mcap")
	if err != nil {
		t.Fatal(err)
	}
	source.bodies["raw/cloud/one.mcap"] = raw
	source = storageFromBodies(source.bodies)
	// 只模拟外部输入。屏蔽夹具的内存写入器，强制网关按真实结果授权访问七牛。
	input := struct {
		// Storage 提供只读原始容器。
		dataset.Storage
	}{Storage: source}
	routes := assembleTestRoutes(t, db, input)
	token := publicToken
	form := `{"name":"云端测力验收","api_key_id":"client"}`
	created := call(routes, "POST", capturesPath, consoleToken, consoleOrigin, "create", form)
	item := workflowResponse[capture.Summary](t, created, 201)
	for i, body := range []string{beginForce, forcePart(0, 2), forcePart(1, 3), finishForce} {
		response := call(routes, "POST", devicePath+item.ID, token, "", domain.ID("request_"), body)
		if response.Code != 200 && !(i == 0 && response.Code == 201) {
			t.Fatalf("采集事件 %d 失败，状态 %d", i, response.Code)
		}
	}
	routes = assembleTestRoutes(t, db, input)
	files := captureArchive(t, call(routes, "GET", capturesPath+"/"+item.ID+"/download", consoleToken, "", "", ""))
	t.Log("云端封存 ZIP 回读文件数", len(files))
	workflowRecording(t, db, routes)
	root := datasetRoot
	root.Prefix += "cloud/"
	check := call(routes, "POST", consoleDatasets+"/directory-check", consoleToken, consoleOrigin, "", testDatasetJSON(t, directoryCheckForm{Location: root}))
	info := workflowResponse[dataset.DirectoryCheck](t, check, 200)
	registration := dataset.DirectoryImport{Name: "云端转换验收", Location: &root, Revision: info.Revision}
	registered := call(routes, "POST", consoleDatasets, consoleToken, consoleOrigin, "raw", testDatasetJSON(t, registration))
	id := workflowResponse[dataset.Dataset](t, registered, 201).ID
	repo := store.NewDatasetRepository(database)
	writer := kodo.NewResultWriter(grants)
	service := dataset.NewDatasetService(repo, source, writer, nil)
	worker := dataset.NewConversionWorker(service, account.NewAccountService(store.NewAccountRepository(database)))
	if processed, err := worker.ConvertNext(ctx); err != nil || !processed {
		t.Fatal("未完成后台转换")
	}
	routes = assembleTestRoutes(t, db, input)
	preview := resultPreview(t, routes, id)
	if len(preview.Samples) != 1 {
		t.Fatal("云端转换预览缺少样本")
	}
	member := auth.WithIdentity(ctx, auth.Identity{Subject: "alpha", WorkspaceID: domain.WorkspaceID, Kind: auth.ConsoleSession})
	var refs []entity.DatasetFile
	if err := db.WithContext(ctx).Where("workspace_id = ? AND revision = ?", domain.WorkspaceID, info.Revision).Find(&refs).Error; err != nil || len(refs) == 0 {
		t.Fatal("缺少云端文件索引")
	}
	for _, ref := range refs {
		body, err := writer.ReadResult(member, domain.WorkspaceID, grant.Location, ref.ObjectKey, ref.Size)
		if err != nil || auth.TokenDigest(string(body)) != ref.Digest || int64(len(body)) != ref.Size {
			t.Fatal("回读对象摘要不符")
		}
		if ref.Path == "meta/info.json" && !json.Valid(body) {
			t.Fatal("元数据无效")
		}
	}
	t.Log("转换产物逐文件回读通过", len(refs))
	// 只将本次随机前缀下的标准文件授权给临时工作台，验证真实七牛子目录分页与重新登记。
	regions, err := kodo.NewRegionResolver().Resolve(ctx, grant.AccessKey, grant.Bucket)
	if err != nil {
		t.Fatal("解析测试空间区域失败")
	}
	recording := grant
	recording.Purpose = storage.Recording
	recording.ConnectionID = "batch_check"
	recording.Prefix += storage.RecordPrefix + "converted/"
	recording.ListOrigin = regions.List
	recording.StatOrigin = regions.Stat
	if err := grants.Save(ctx, recording, true); err != nil {
		t.Fatal("保存临时录制源失败")
	}
	routes, _, batches := assembleBatchRoutes(t, db, nil, modelconnection.NewHTTPClient(), net.DefaultResolver, 1)
	formBatch := testDatasetJSON(t, datasetbatch.Request{Name: "云端分区回读", Root: recording.Location})
	batch := workflowResponse[datasetbatch.Summary](t, call(routes, "POST", batchPath, consoleToken, consoleOrigin, "batch", formBatch), 202)
	for range 4 {
		processed, err := batches.Advance(ctx)
		if err != nil {
			t.Fatal("云端分区推进失败")
		}
		if !processed {
			break
		}
	}
	page := workflowResponse[datasetbatch.Page](t, call(routes, "GET", batchPath+"/"+batch.ID, consoleToken, "", "", ""), 200)
	if !page.Scanned || page.Total != 1 || page.Completed != 1 || page.Failed != 0 || page.Episodes != 1 || page.Bytes <= 0 {
		t.Fatalf("分区回读异常，已发现 %d，已完成 %d，失败 %d", page.Total, page.Completed, page.Failed)
	}
	t.Log("真实云端分区回读通过，输入字节", page.Bytes)
}
