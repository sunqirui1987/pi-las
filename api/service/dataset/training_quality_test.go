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
