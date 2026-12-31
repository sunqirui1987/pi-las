// 本文件提取逐示范的可核验覆盖指标。模型置信度只接受明确的专用字段。
package dataset

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/review"
)

// TrainingEvidence 只包含索引与结构化标注可提供的事实，缺少模型评估时不猜测概率。
type TrainingEvidence struct {
	Camera     bool
	State      bool
	Action     bool
	Annotated  bool
	Timeline   bool
	Confidence *float64
}

// trainingEvidence 仅识别范围为零至一的样本级训练置信度，避免混入物体或像素置信度。
func trainingEvidence(sample PreviewSample, profile TrainingProfile) TrainingEvidence {
	facts := TrainingEvidence{
		Camera:   len(profile.Cameras) > 0,
		State:    len(profile.State) > 0,
		Action:   len(profile.Action) > 0,
		Timeline: len(sample.Episode.ActionSegments) > 0,
	}
	for _, label := range sample.Annotations {
		if label.Semantic != "training_confidence" && label.Field != "training_confidence" {
			if !review.NeedsInspection(label.Text) {
				facts.Annotated = true
			}
			continue
		}
		var value *float64
		if json.Unmarshal([]byte(label.Text), &value) == nil && value != nil && *value >= 0 && *value <= 1 && (facts.Confidence == nil || *value < *facts.Confidence) {
			facts.Confidence = value
		}
	}
	return facts
}

// labelRevision 绑定结果标注、动作段与来源编号，保持原录制修订与标注修订的独立性。
func labelRevision(samples []PreviewSample) (string, error) {
	digest := sha256.New()
	encoder := json.NewEncoder(digest)
	for _, sample := range samples {
		if err := encoder.Encode(sample); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}
