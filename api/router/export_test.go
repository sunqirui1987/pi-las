// 本文件验证真实路由交付的文件内容、断点重入和完成清单，使用内存结果存储。
package router_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/workflow/graph"
	flowrun "github.com/sunqirui1987/pi-las/api/service/workflow/run"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// deliveryBucket 在真实录制索引之外独立保存结果，允许在发布清单前模拟写入中断。
type deliveryBucket struct {
	// datasetStorage 提供共享分片的两条录制。
	*datasetStorage
	root      storage.Location
	files     map[string][]byte
	interrupt bool
	// remaining 指定故障前允许成功的新对象数，避免依赖分片遍历顺序。
	remaining int
	mu        sync.Mutex
}

// Targets 仅在本工作台列出指定的结果目录。
func (b *deliveryBucket) Targets(_ context.Context, workspace string) ([]storage.Location, error) {
	if workspace != domain.WorkspaceID {
		return nil, domain.Problem("NO_ALLOWED_ROUTE", "workspace", "范围不符")
	}
	return []storage.Location{b.root}, nil
}

// CheckResultRoot 在模拟写入与登记间复核当前工作台和根。
func (b *deliveryBucket) CheckResultRoot(_ context.Context, workspace string, root storage.Location) error {
	if workspace != domain.WorkspaceID || root != b.root {
		return storage.NoReadRoute()
	}
	return nil
}

// WriteResult 阻止错误的根目录、不一致的同名内容以及指定的模拟失败。
func (b *deliveryBucket) WriteResult(_ context.Context, workspace string, root storage.Location, key string, data []byte) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if workspace != domain.WorkspaceID || root != b.root {
		return false, domain.Problem("NO_ALLOWED_ROUTE", "location", "目录不符")
	}
	if old, ok := b.files[key]; ok {
		if !bytes.Equal(old, data) {
			return false, domain.Problem("CONFLICT", "location", "文件内容不一致")
		}
		return true, nil
	}
	if b.interrupt {
		if b.remaining == 0 {
			return false, domain.Problem("CONFLICT", "location", "模拟对象冲突")
		}
		b.remaining--
	}
	b.files[key] = bytes.Clone(data)
	return false, nil
}

// newManagedBucket 显式使用可回读的内存结果存储，重建服务时沿用同一对象集。
func newManagedBucket(source *datasetStorage) *deliveryBucket {
	return &deliveryBucket{
		datasetStorage: source,
		root:           storage.Location{ConnectionID: "delivery", Bucket: "outputs", Prefix: "reviewed/"},
		files:          make(map[string][]byte),
	}
}

// ReadResult 按授权根读取托管对象，长度与摘要由业务层独立核对。
func (b *deliveryBucket) ReadResult(_ context.Context, workspace string, root storage.Location, key string, limit int64) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if workspace != domain.WorkspaceID || root != b.root {
		return nil, storage.NoReadRoute()
	}
	body, ok := b.files[key]
	if !ok || int64(len(body)) > limit+1 {
		return nil, domain.Problem("STORAGE_UNAVAILABLE", "file", "测试对象不可读取")
	}
	return bytes.Clone(body), nil
}

// TestExportRecovery 先中断导出，再核对重试复用、每项校验和以及重复导出。
func TestExportRecovery(t *testing.T) {
	db := newMemberTestDatabase(t)
	bucket := &deliveryBucket{
		datasetStorage: newEpisodeStorage(t),
		root:           storage.Location{ConnectionID: "delivery", Bucket: "outputs", Prefix: "reviewed/"},
		files:          make(map[string][]byte),
	}
	routes, pool := workflowFixture(t, db, bucket)
	input := workflowRecording(t, db, routes)
	change := workflow.Change{
		Name: "完整交付",
		Graph: graph.Canvas{
			Edges: []graph.Edge{{From: graph.InputNode, To: graph.OutputNode}},
		},
	}
	created := call(routes, http.MethodPost, consoleWorkflows, consoleToken, consoleOrigin, "", testDatasetJSON(t, change))
	flow := workflowResponse[workflow.Detail](t, created, http.StatusCreated)
	runs := consoleWorkflows + "/" + flow.ID + "/runs"
	body := testDatasetJSON(t, flowrun.Request{Revision: flow.Revision, DatasetID: input})
	submitted := call(routes, http.MethodPost, runs, consoleToken, consoleOrigin, "export", body)
	queued := workflowResponse[flowrun.View](t, submitted, http.StatusAccepted)
	runQueuedStep(t, t.Context(), pool)
	polled := call(routes, http.MethodGet, runs+"/"+queued.ID, consoleToken, "", "", "")
	result := workflowResponse[flowrun.View](t, polled, http.StatusOK)
	if result.ResultID == "" {
		t.Fatal("没有发布结果")
	}
	// export 只允许固定输入，不接受目录或文件名。
	export := func(id string, status int) dataset.ExportReceipt {
		t.Helper()
		response := call(routes, http.MethodPut, consoleDatasets+"/"+id+"/export", consoleToken, consoleOrigin, "", `{"connection_id":"delivery"}`)
		return workflowResponse[dataset.ExportReceipt](t, response, status)
	}

	var version entity.DatasetVersion
	if err := db.WithContext(t.Context()).Where("workspace_id = ? AND dataset_id = ?", domain.WorkspaceID, result.ResultID).Take(&version).Error; err != nil {
		t.Fatal(err)
	}
	var file entity.CloudFile
	if json.Unmarshal(version.Snapshot, &file) != nil || bytes.Contains(version.Snapshot, []byte("samples")) || file.ObjectKey == "" {
		t.Fatal("数据库只能登记清单引用")
	}
	if len(bucket.files) != 1 || len(bucket.files[file.ObjectKey]) == 0 {
		t.Fatal("工作流应只写入结果清单，不能把复制原始轨迹和视频作为发布前提")
	}
	rawReceipt := export(input, http.StatusOK)
	if rawReceipt.Files == 0 || rawReceipt.Prefix == bucket.root.Prefix+"output/workflow/exports/"+result.ResultID+"/"+file.Digest+"/" {
		t.Fatal("原始登记未独立导出")
	}
	originalManifest := bucket.files[file.ObjectKey]
	bucket.files[file.ObjectKey] = make([]byte, len(originalManifest))
	export(result.ResultID, http.StatusConflict)
	bucket.files[file.ObjectKey] = originalManifest
	before := len(bucket.files)
	prefix := "output/workflow/exports/" + result.ResultID + "/" + file.Digest + "/"
	// 对象清单保持不变，模拟交付时读到了等长但已损坏的正文。
	key := "raw/episodes/" + framePath
	original := bucket.bodies[key]
	bucket.bodies[key] = make([]byte, len(original))
	export(result.ResultID, http.StatusBadRequest)
	if bucket.files[prefix+"_SUCCESS.json"] != nil {
		t.Fatal("轨迹分片损坏时不能发布完成清单")
	}
	bucket.bodies[key] = original
	bucket.remaining = 1
	bucket.interrupt = true
	export(result.ResultID, http.StatusConflict)
	if len(bucket.files) != before+1 || bucket.files[prefix+"_SUCCESS.json"] != nil {
		t.Fatal("未完成时不应发布清单")
	}
	bucket.interrupt = false
	receipt := export(result.ResultID, http.StatusOK)
	if receipt.Reused != 1 || receipt.Files != len(bucket.files)-before || receipt.Prefix != "reviewed/"+prefix || receipt.Bytes <= 0 {
		t.Fatalf("回执不符 %+v", receipt)
	}
	var manifest struct {
		Dataset  string `json:"dataset_id"`
		Episodes int
		Files    []struct {
			Path   string
			Size   int
			SHA256 string
		}
	}
	if err := json.Unmarshal(bucket.files[prefix+"_SUCCESS.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Dataset != result.ResultID || manifest.Episodes != 2 || len(manifest.Files) != receipt.Files-1 {
		t.Fatal("完成清单未覆盖已发布内容")
	}
	for _, file := range manifest.Files {
		data := bucket.files[prefix+file.Path]
		if len(data) == 0 || len(data) != file.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != file.SHA256 {
			t.Fatalf("摘要不符 %s", file.Path)
		}
	}
	if bytes.Count(bucket.files[prefix+"meta/annotations.jsonl"], []byte("\n")) != 2 {
		t.Fatal("标注行数错误")
	}
	if again := export(result.ResultID, http.StatusOK); again.Reused != receipt.Files {
		t.Fatal("重复交付没有复用所有文件")
	}
}
