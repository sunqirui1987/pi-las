// 本文件提取逐示范的可核验覆盖指标。模型置信度只接受明确的专用字段。
package dataset

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/review"
)

// TrainingEvidence 只包含索引与结构化标注可提供的事实，缺少模型评估时不猜测概率。
type TrainingEvidence struct {
	Track          []lerobot.ActionSegment
	Cleared        bool
	Steps          int
	Frames         int64
	SubtaskFrames  int64
	Camera         bool
	State          bool
	Action         bool
	ReviewRequired bool
	Annotated      bool
	Timeline       bool
	Confidence     *float64
}

// trainingEvidence 仅识别范围为零至一的样本级训练置信度，避免混入物体或像素置信度。
func trainingEvidence(sample PreviewSample, profile TrainingProfile) TrainingEvidence {
	facts := TrainingEvidence{
		Frames:   sample.Episode.Length,
		Camera:   len(profile.Cameras) > 0,
		State:    len(profile.State) > 0,
		Action:   len(profile.Action) > 0,
		Timeline: len(sample.Episode.ActionSegments) > 0,
	}
	facts.Cleared = sample.TimelineCleared
	facts.Steps = len(sample.Episode.ActionSegments)
	// 预检持有只读的短轨道，按字段比较内容，避免摘要编码失败导致漏报冲突。
	facts.Track = sample.Episode.ActionSegments
	// 从首条持续指令起一直有效，动作观察区间的终点不清空指令。
	for _, segment := range sample.Episode.ActionSegments {
		if segment.Subtask != "" {
			facts.SubtaskFrames = facts.Frames - int64(lerobot.StartFrame(segment.InstructionStart(), sample.Episode.FPS, facts.Frames))
			break
		}
	}
	for _, label := range sample.Annotations {
		// 质检和深度产物清单既不替代动作标注，也不提高标注覆盖分。
		switch label.OperatorID {
		case "embodied_annotation_quality_check", "las_embodied_precheck":
			facts.ReviewRequired = facts.ReviewRequired || review.TrainingAlert(label)
			continue
		case "las_video_depth":
			continue
		}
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

// exportIssues 逐个物理来源检查训练目录的必要声明，不阻止通用读取或推断机器人型号。
func (p TrainingProfile) exportIssues() []string {
	var issues []string
	if p.Robot == "" {
		issues = append(issues, "未声明机型")
	}
	if p.FPS < 1 || p.FPS != float64(int(p.FPS)) {
		issues = append(issues, "需要整数帧率")
	}
	if len(p.State) == 0 {
		issues = append(issues, "缺少状态")
	}
	if len(p.Action) == 0 {
		issues = append(issues, "缺少控制动作")
	}
	if duplicateAxis(p.State) || duplicateAxis(p.Action) {
		issues = append(issues, "状态或动作轴名重复")
	}
	if len(p.Cameras) == 0 {
		issues = append(issues, "缺少相机")
	}
	invalidName := false
	invalidSize := len(p.CameraShapes) != len(p.Cameras)
	for _, key := range p.Cameras {
		suffix, ok := strings.CutPrefix(key, "observation.images.")
		if !ok || suffix == "" {
			invalidName = true
		}
	}
	for i, shape := range p.CameraShapes {
		channels := 3
		if i < len(p.Cameras) && p.DepthUnits[p.Cameras[i]] != "" {
			channels = 1
		}
		if len(shape) != 3 || shape[0] < 1 || shape[1] < 1 || shape[2] != channels {
			invalidSize = true
		}
	}
	if invalidName {
		issues = append(issues, "机位字段须为 observation.images.<机位名>")
	}
	if invalidSize {
		issues = append(issues, "缺少有效的 RGB 机位尺寸")
	}
	return issues
}

// duplicateAxis 检查单个向量内的重名，允许控制和反馈使用相同关节名。
func duplicateAxis(names []string) bool {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if seen[name] {
			return true
		}
		seen[name] = true
	}
	return false
}
