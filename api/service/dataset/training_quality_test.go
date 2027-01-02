// 本文件验证训练质量评测只采用明确的样本级分数，未提供的内容不加分。
package dataset

import "testing"

// TestTrainingEvidence 覆盖重复评测、无效范围及其他任务的置信度。
func TestTrainingEvidence(t *testing.T) {
	sample := PreviewSample{Annotations: []Annotation{
		{Field: "training_confidence", Text: "0.62"},
		{Semantic: "training_confidence", Text: "0.91"},
		{Semantic: "training_confidence", Text: "-1"},
	}}
	facts := trainingEvidence(sample, TrainingProfile{})
	if facts.Annotated || facts.Confidence == nil || *facts.Confidence != 0.62 {
		t.Fatal("置信度被计作标注或重复评测取值不正确")
	}
	sample.Annotations = []Annotation{{Field: "object_confidence", Text: "0.8"}}
	facts = trainingEvidence(sample, TrainingProfile{})
	if facts.Confidence != nil {
		t.Fatal("物体分数被误判为训练置信度")
	}
}

// TestExportIssues 只要求声明具备真实字段，单机位和未知机型不依赖模型模板。
func TestExportIssues(t *testing.T) {
	profile := TrainingProfile{
		Robot:        "custom",
		FPS:          20,
		Cameras:      []string{"observation.images.side"},
		CameraShapes: [][]int{{480, 640, 3}},
		State:        []string{"a", "b"},
		Action:       []string{"a"},
	}
	if issues := profile.exportIssues(); len(issues) != 0 {
		t.Fatalf("错误拒绝自定义机型 %v", issues)
	}
	profile.State[1] = "a"
	profile.Robot = ""
	profile.FPS = 29.97
	profile.CameraShapes[0] = nil
	profile.Action = nil
	if issues := profile.exportIssues(); len(issues) != 5 {
		t.Fatalf("缺少导出诊断 %v", issues)
	}
}

// TestTrainingReview 检查质检结论、预检和深度摘要均不能冒充训练标注。
func TestTrainingReview(t *testing.T) {
	for _, tc := range []struct {
		operator string
		kind     string
		value    string
		alert    bool
	}{
		{"embodied_annotation_quality_check", "object", `{"verdict":"REJECT"}`, true},
		{"embodied_annotation_quality_check", "object", `{"verdict":"PASS"}`, false},
		{"embodied_annotation_quality_check", "string", "REVIEW", true},
		{"las_embodied_precheck", "object", `{"preset_checks":[{"items":[{"status":"flagged"}]}]}`, true},
		{"las_embodied_precheck", "array", `[{"summary":{"review_count":1}}]`, true},
		{"las_embodied_precheck", "array", `[{"items":[{"status":"passed"}]}]`, false},
		{"las_video_depth", "object", `{"artifacts":["depth.npy"]}`, false},
	} {
		sample := PreviewSample{Annotations: []Annotation{{
			OperatorID: tc.operator,
			ValueType:  tc.kind,
			Text:       tc.value,
		}}}
		facts := trainingEvidence(sample, TrainingProfile{})
		if facts.Annotated || facts.ReviewRequired != tc.alert {
			t.Fatalf("错误的训练质检结论 %s", tc.operator)
		}
	}
}
