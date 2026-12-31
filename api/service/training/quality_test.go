// 本文件验证相同示范跨来源只计一次，置信度缺失不推断为零或满分。
package training

import (
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// TestTrainingQuality 合并互补标签，缺少评测的示范只参与资料覆盖统计。
func TestTrainingQuality(t *testing.T) {
	item := &observation{mask: 7}
	high, low := 0.9, 0.7
	item.combine(dataset.TrainingEvidence{Camera: true, Annotated: true, Confidence: &high})
	item.combine(dataset.TrainingEvidence{Camera: true, Timeline: true, Confidence: &low})
	empty := &observation{mask: 8}
	q := score([]*observation{item, empty})
	if q.Score != 30 || q.Removed != 2 || q.Assessed != 1 || q.Confidence == nil || *q.Confidence != low {
		t.Fatal("质量分重复计入来源或置信度分母错误")
	}
	if score([]*observation{empty}).Confidence != nil {
		t.Fatal("无评测数据不能产生置信度")
	}
}
