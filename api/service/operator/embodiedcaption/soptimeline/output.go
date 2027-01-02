// 本文件校验候选 SOP 时序标注的结果结构和业务约束。
package soptimeline

import (
	"slices"

	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// sopSegment 保留与候选清单一致的任务描述和匹配时间。
type sopSegment struct {
	embodiedcaption.Span
	Description string `json:"description"`
}

// output 是 final_summary 解码后的场景结果。
type output struct {
	Segments []sopSegment `json:"segments"`
}

// validateSOP 拒绝凭空生成 SOP 或未按原视频时间排序的区间。
func validateSOP(raw []byte, data *input, duration *float64) string {
	var summary output
	if !embodiedcaption.DecodeStrict(raw, &summary) || summary.Segments == nil {
		return "invalid_annotation_structure"
	}
	previousStart := data.Start
	for _, segment := range summary.Segments {
		if !segment.ValidIn(data.Input, duration) {
			return "invalid_annotation_time"
		}
		if *segment.Start < previousStart {
			return "invalid_annotation_order"
		}
		if !slices.Contains(data.Candidates, segment.Description) {
			return "invalid_annotation_candidate"
		}
		previousStart = *segment.Start
	}
	return ""
}
