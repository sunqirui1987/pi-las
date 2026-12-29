// 本文件校验动作时序标注的结果结构和业务约束。
package actiontimeline

import (
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// actionSegment 描述原子动作、时间和技能标签。
type actionSegment struct {
	embodiedcaption.Span
	Skill       string `json:"skill"`
	Description string `json:"description"`
}

// output 是 final_summary 解码后的场景结果。
type output struct {
	Description string          `json:"task_description"`
	Segments    []actionSegment `json:"segments"`
}

// validateActions 校验任务概述、每段技能及动作区间不重叠。
func validateActions(raw []byte, data *input, duration *float64) bool {
	var summary output
	if !embodiedcaption.DecodeStrict(raw, &summary) || !embodiedcaption.HasText(summary.Description) || summary.Segments == nil {
		return false
	}
	previousEnd := data.Start
	for _, segment := range summary.Segments {
		if !segment.ValidIn(data.Input, duration) || *segment.Start < previousEnd || !embodiedcaption.HasText(segment.Skill) || !embodiedcaption.HasText(segment.Description) {
			return false
		}
		previousEnd = *segment.End
	}
	return true
}
