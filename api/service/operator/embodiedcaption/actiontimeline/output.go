// 本文件校验动作时序标注的结果结构和业务约束。
package actiontimeline

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// actionSegment 描述原子动作、时间和技能标签。
type actionSegment struct {
	embodiedcaption.Span
	SubtaskStart *float64 `json:"subtask_start,omitempty"`
	Subtask      string   `json:"subtask"`
	Skill        string   `json:"skill"`
	Description  string   `json:"description"`
}

// output 是 final_summary 解码后的场景结果。
type output struct {
	Description string          `json:"task_description"`
	Segments    json.RawMessage `json:"segments"`
}

// validateActions 允许没有可辨认动作的空窗，有动作时每段都必须有独立指令。
func validateActions(raw []byte, data *input, duration *float64) string {
	var summary output
	if !embodiedcaption.DecodeStrict(raw, &summary) || !embodiedcaption.HasText(summary.Description) || len(summary.Segments) == 0 || summary.Segments[0] != '[' {
		return "invalid_annotation_structure"
	}
	// 与 LeRobot 的动作扩展上限一致，避免模型回执成功后无法写入主轨。
	if len(summary.Segments) > 64<<10 {
		return "invalid_annotation_size"
	}
	var segments []actionSegment
	if !embodiedcaption.DecodeStrict(summary.Segments, &segments) {
		return "invalid_annotation_structure"
	}
	if len(segments) > 128 {
		return "invalid_annotation_size"
	}
	previousEnd := data.Start
	for _, segment := range segments {
		if !segment.ValidIn(data.Input, duration) {
			return "invalid_annotation_time"
		}
		if at := segment.SubtaskStart; at != nil && (*at < previousEnd || *at > *segment.Start) {
			return "invalid_annotation_time"
		}
		if *segment.Start < previousEnd {
			return "invalid_annotation_overlap"
		}
		if !embodiedcaption.HasText(segment.Skill) || len(segment.Skill) > 128 || !embodiedcaption.HasText(segment.Description) || len(segment.Description) > 1024 {
			return "invalid_annotation_action"
		}
		if !embodiedcaption.HasText(segment.Subtask) || len(segment.Subtask) > 1024 {
			return "invalid_annotation_subtask"
		}
		previousEnd = *segment.End
	}
	return ""
}
