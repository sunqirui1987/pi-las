// 本文件检查人工修订不能丢失物品实例、交互证据和时间轴语义。
package dataset

import (
	"os"
	"strings"
	"testing"

	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/review"
)

// TestCorrectionFormats 以真实物品识别示例构造无效修订，另验证文本和动作类型边界。
func TestCorrectionFormats(t *testing.T) {
	data, err := os.ReadFile("../operator/embodiedcaption/objectrecognition/examples/output.json")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	original := Annotation{Text: source}
	if err := review.ValidateCorrection(original, source, 6); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"obj_001", "item1"},
		{"right_arm", "third_arm"},
		{`"end": 6`, `"end": 7`},
		{`"category": "垃圾桶"`, `"category": ""`},
		{"objects", "removed"},
		{"interactions", "removed"},
	} {
		if review.ValidateCorrection(original, strings.Replace(source, change[0], change[1], 1), 6) == nil {
			t.Errorf("未拒绝错误字段 %s", change[0])
		}
	}
	for _, tc := range []struct {
		before, after string
		valid         bool
	}{
		{"原文", "校订", true},
		{"原文", "", false},
		{"原文", "x\x00", false},
		{"[]", "{}", false},
		{"[]", "[1]", true},
		{"[]", "[", false},
		{`{"segments":[]}`, `{}`, false},
		{`{"segments":[]}`, `{"segments":[{"start":0,"end":1,"description":""}]}`, false},
		{`{"task_description":"任务","segments":[]}`, `{"segments":[]}`, false},
	} {
		if err := review.ValidateCorrection(Annotation{Text: tc.before}, tc.after, 1); (err == nil) != tc.valid {
			t.Errorf("修订判定错误 %q", tc.after)
		}
	}
}

// TestPrimaryReview 只允许当前主轨的校对更新动作分段，移除主轨不能提升其他分支。
func TestPrimaryReview(t *testing.T) {
	original := `{"task_description":"初标","segments":[{"start":0,"end":1,"skill":"Pick","description":"抓取"}]}`
	changed := `{"task_description":"复核","segments":[{"start":0,"end":2,"skill":"Pick","description":"抓取"}]}`
	samples := []PreviewSample{{
		PrimaryAction: "chosen",
		Annotations: []Annotation{
			{ID: "chosen", Kind: "actions", Text: original},
			{ID: "other", Kind: "actions", Text: original},
		},
	}}
	sample := &samples[0]
	sample.Episode.FPS = 10
	sample.Episode.Length = 30
	if err := sample.ApplyActionSummary(original); err != nil {
		t.Fatal(err)
	}
	if err := correctSamples(samples, []Correction{{ID: "other", Text: &changed}}); err != nil {
		t.Fatal(err)
	}
	if sample.Episode.ActionSegments[0].End != 1 {
		t.Fatal("旁支校对覆盖主轨")
	}
	if err := correctSamples(samples, []Correction{{ID: "chosen", Remove: true}}); err != nil {
		t.Fatal(err)
	}
	if len(sample.Episode.ActionSegments) != 0 || sample.PrimaryAction != "" || len(sample.Annotations) != 1 {
		t.Fatal("删除主轨时错误地改写其他标注")
	}
}

// TestManifestTimeline 核对工作流与校对共用的云清单，原始接触区间不能冒充选定主轨。
func TestManifestTimeline(t *testing.T) {
	const generated = `{"task_description":"打开盒子","segments":[{"start":3.7,"subtask_start":0,"end":5.8,"skill":"掀起","description":"抬起盒盖","subtask":"掀起盒盖"}]}`
	manifest := resultManifest{Samples: []PreviewSample{{}}}
	sample := &manifest.Samples[0]
	sample.Episode.Length = 240
	sample.Episode.FPS = 30
	if err := sample.ApplyActionSummary(`{"segments":[{"start":3.83,"end":4.73,"skill":"接触","description":"原始动作"}]}`); err != nil {
		t.Fatal(err)
	}
	if err := manifest.validateTimelines(); err != nil {
		t.Fatal(err)
	}
	sample.PrimaryAction = "chosen"
	if manifest.validateTimelines() == nil {
		t.Fatal("缺失主轨时沿用了原始动作")
	}
	sample.Annotations = []Annotation{{ID: "chosen", Kind: "actions", Text: generated}}
	if manifest.validateTimelines() == nil {
		t.Fatal("选定动作与时间轴冲突时仍可发布")
	}
	if err := sample.ApplyActionSummary(generated); err != nil {
		t.Fatal(err)
	}
	if err := manifest.validateTimelines(); err != nil {
		t.Fatal(err)
	}
	if facts := trainingEvidence(*sample, TrainingProfile{}); facts.SubtaskFrames != 240 || sample.Episode.ActionSegments[0].Start != 3.7 {
		t.Fatal("首帧指令未覆盖整条示范或覆盖了观察时间")
	}
	*sample.Episode.ActionSegments[0].SubtaskStart = 0.1
	if manifest.validateTimelines() == nil {
		t.Fatal("主轨指令提前量不同仍允许发布")
	}
	*sample.Episode.ActionSegments[0].SubtaskStart = 0
	edited := strings.Replace(generated, "掀起盒盖", "向左掀起盒盖", 1)
	if err := correctSamples(manifest.Samples, []Correction{{ID: "chosen", Text: &edited}}); err != nil {
		t.Fatal(err)
	}
	if err := manifest.validateTimelines(); err != nil || sample.Episode.ActionSegments[0].Subtask != "向左掀起盒盖" {
		t.Fatal("人工校对未同步更新同一主轨")
	}
	sample.Episode.ActionSegments[0].Subtask = ""
	if manifest.validateTimelines() == nil {
		t.Fatal("时间相同但子任务丢失时仍可发布")
	}
}

// TestManualSubtask 允许只写指令，拒绝非法区间、无效字符、标识冲突和缺少修订。
func TestManualSubtask(t *testing.T) {
	const valid = `{"task_description":"取物","segments":[{"start":0,"end":1,"skill":"Pick","subtask":"抓杯子"}]}`
	for _, tc := range []struct {
		text      string
		revision  string
		collision bool
		valid     bool
	}{
		{valid, "rev", false, true},
		{`{"task_description":"","segments":[{"start":0,"end":1,"skill":"","subtask":"抓杯子"}]}`, "rev", false, true},
		{`{"task_description":"","segments":[{"start":0,"end":1,"skill":"","description":"动作"}]}`, "rev", false, false},
		{valid, "", false, false},
		{valid, "rev", true, false},
		{strings.Replace(valid, "抓杯子", `抓\u0000杯子`, 1), "rev", false, false},
		{strings.Replace(valid, "抓杯子", strings.Repeat("杯", 342), 1), "rev", false, false},
		{strings.Replace(valid, `"end":1`, `"end":1.01`, 1), "rev", false, false},
	} {
		samples := []PreviewSample{{Revision: "rev"}}
		sample := &samples[0]
		sample.Episode.Length = 10
		sample.Episode.FPS = 10
		if tc.collision {
			sample.Annotations = []Annotation{{ID: manualTimeline, Kind: "objects", Text: "{}"}}
		}
		err := correctSamples(samples, []Correction{{
			ID:       manualTimeline,
			Text:     &tc.text,
			Revision: tc.revision,
		}})
		if (err == nil) != tc.valid {
			t.Fatal("人工子任务校验结果不符合预期")
		}
		if tc.valid && (sample.PrimaryAction != manualTimeline || sample.Episode.ActionSegments[0].Subtask != "抓杯子") {
			t.Fatal("人工指令未写入主轨")
		}
	}
}
