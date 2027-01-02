//go:build capacitytest

// 本文件仅用于显式容量验收。创建百万条真实 PostgreSQL 元数据，不申请云端存储。
package router_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/datasetbatch"
)

// TestDatasetCapacity 用每份 100 MB 的合成引用检查 100 TB 量级的统计、目录和尾页定位。
func TestDatasetCapacity(t *testing.T) {
	db := newMemberTestDatabase(t).WithContext(t.Context())
	routes := assembleTestRoutes(t, db, nil)
	const count = 1000000
	const size = 100000000
	batch := entity.DatasetBatch{
		WorkspaceID: domain.WorkspaceID,
		ID:          "batch_scale",
		Subject:     "alpha",
		Name:        "容量验收",
		Scanned:     true,
		Total:       count,
		Completed:   count,
		Episodes:    count,
		Bytes:       count * size,
	}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for start := 0; start < count; start += 1000 {
		rows := make([]entity.Dataset, 1000)
		parts := make([]entity.DatasetPartition, 1000)
		for i := range rows {
			id := fmt.Sprintf("sample_%07d", start+i+1)
			prefix := "raw/" + id + "/"
			rows[i] = entity.Dataset{
				WorkspaceID:  domain.WorkspaceID,
				Name:         id,
				CreatedAt:    &created,
				ID:           id,
				Source:       "KODO",
				Format:       entity.DatasetFormat,
				ConnectionID: "test",
				Bucket:       "bucket",
				Prefix:       prefix,
			}
			parts[i] = entity.DatasetPartition{
				WorkspaceID: domain.WorkspaceID,
				BatchID:     batch.ID,
				Position:    int64(start + i + 1),
				Phase:       datasetbatch.Done,
				Prefix:      prefix,
				DatasetID:   id,
				Bytes:       size,
				Episodes:    1,
			}
		}
		if err := db.Create(&rows).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&parts).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, suffix := range []string{"", "?after=" + created.Format(time.RFC3339) + "~sample_0000051"} {
		start := time.Now()
		response := call(routes, "GET", consoleDatasets+suffix, consoleToken, "", "", "")
		page := workflowResponse[dataset.CatalogPage](t, response, 200)
		if len(page.Items) != dataset.CatalogSize || suffix != "" && page.Items[49].Name != "sample_0000001" {
			t.Fatal("目录游标未返回预期记录")
		}
		t.Logf("目录%s 行数 %d 响应 %d 字节 耗时 %v", suffix, len(page.Items), response.Body.Len(), time.Since(start))
	}
	start := time.Now()
	response := call(routes, "GET", batchPath+"/"+batch.ID+"?after=999950", consoleToken, "", "", "")
	page := workflowResponse[datasetbatch.Page](t, response, 200)
	if len(page.Items) != 50 || page.Items[49].Position != count || page.Bytes != count*size || page.Next != 0 {
		t.Fatal("分区尾页或汇总错误")
	}
	t.Logf("分区尾页响应 %d 字节 耗时 %v", response.Body.Len(), time.Since(start))
}
