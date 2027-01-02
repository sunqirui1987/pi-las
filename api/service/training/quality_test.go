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

// TestTrainingTimelineCoverage 不叠加不同版本的子任务帧数，保留任一版本的复核提示。
func TestTrainingTimelineCoverage(t *testing.T) {
	item := &observation{mask: 7}
	item.combine(dataset.TrainingEvidence{Frames: 30})
	item.combine(dataset.TrainingEvidence{Frames: 30, Timeline: true, SubtaskFrames: 12})
	item.combine(dataset.TrainingEvidence{Frames: 30, Timeline: true, SubtaskFrames: 21, ReviewRequired: true})
	q := score([]*observation{item})
	if q.Frames != 30 || q.SubtaskFrames != 12 || q.ReviewRequired != 1 {
		t.Fatal("重复版本的时间线或质检统计错误")
	}
}

// TestChooseClearedTrack 原轨与清空版冲突时必须逐条选择，质量统计跟随决定。
func TestChooseClearedTrack(t *testing.T) {
	active := dataset.TrainingEvidence{Timeline: true, SubtaskFrames: 20}
	item := &observation{id: "sample", options: []timelineOption{
		{Alias: "set-01", evidence: active},
		{Alias: "set-02", Cleared: true, evidence: dataset.TrainingEvidence{Cleared: true}},
	}}
	for _, choice := range []string{"", "set-01", "set-02", "unknown"} {
		plan := Plan{}
		choices := map[string]string{}
		if choice != "" {
			choices[item.id] = choice
		}
		err := plan.selectTimelines([]*observation{item}, choices)
		if (err != nil) != (choice == "unknown") || (len(plan.Issues) > 0) != (choice == "") || (item.facts.SubtaskFrames == 20) != (choice == "set-01") {
			t.Fatal("冲突选择和质量统计不一致", choice)
		}
	}
}
