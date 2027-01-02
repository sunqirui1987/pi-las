// 本文件校验动作时序标注的结果结构和业务约束。
package actiontimeline

import (
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// actionSegment 描述原子动作、时间和技能标签。
type actionSegment struct {
	embodiedcaption.Span
	Subtask     string `json:"subtask"`
	Skill       string `json:"skill"`
	Description string `json:"description"`
}

// output 是 final_summary 解码后的场景结果。
type output struct {
	Description string          `json:"task_description"`
	Segments    []actionSegment `json:"segments"`
}

// validateActions 允许没有可辨认动作的空窗，有动作时每段都必须有独立指令。
func validateActions(raw []byte, data *input, duration *float64) string {
	var summary output
	if !embodiedcaption.DecodeStrict(raw, &summary) || !embodiedcaption.HasText(summary.Description) || summary.Segments == nil {
		return "invalid_annotation_structure"
	}
	previousEnd := data.Start
	for _, segment := range summary.Segments {
		if !segment.ValidIn(data.Input, duration) {
			return "invalid_annotation_time"
		}
		if *segment.Start < previousEnd {
			return "invalid_annotation_overlap"
		}
		if !embodiedcaption.HasText(segment.Skill) || !embodiedcaption.HasText(segment.Description) {
			return "invalid_annotation_action"
		}
		if !embodiedcaption.HasText(segment.Subtask) || len(segment.Subtask) > 1024 || strings.ContainsRune(segment.Subtask, 0) {
			return "invalid_annotation_subtask"
		}
		previousEnd = *segment.End
	}
	return ""
}
