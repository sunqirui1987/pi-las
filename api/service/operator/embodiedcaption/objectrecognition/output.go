// 本文件校验交互物品识别的结果结构和业务约束。
package objectrecognition

import (
	"regexp"
	"strings"

	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// interaction 记录一个物品实例在一段时间内的可见交互证据。
type interaction struct {
	embodiedcaption.Span
	Arm      string `json:"arm"`
	Evidence string `json:"evidence"`
}

// objectInstance 按稳定编号归并同一物品的多次交互。
type objectInstance struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	Interactions []interaction `json:"interactions"`
}

// objectCategory 按分类组织同一视频中的物品实例。
type objectCategory struct {
	Category  string           `json:"category"`
	Instances []objectInstance `json:"instances"`
}

// instanceID 限定稳定实例标识。
var instanceID = regexp.MustCompile(`^obj_[0-9]{3,}$`)

// output 是 final_summary 解码后的场景结果。
type output struct {
	Objects []objectCategory `json:"objects"`
}

// validateObjects 校验实例唯一、分类存在且每次交互提供可见证据。
func validateObjects(raw []byte, data *input, duration *float64) string {
	var summary output
	if !embodiedcaption.DecodeStrict(raw, &summary) || summary.Objects == nil {
		return "invalid_annotation_structure"
	}
	ids := make(map[string]bool)
	categories := make(map[string]bool)
	for _, group := range summary.Objects {
		category := strings.TrimSpace(group.Category)
		if category == "" || len(group.Instances) == 0 || categories[category] {
			return "invalid_annotation_category"
		}
		categories[category] = true
		for _, instance := range group.Instances {
			if ids[instance.ID] || !instanceID.MatchString(instance.ID) {
				return "invalid_annotation_id"
			}
			if reason := validateInstance(instance, data, duration); reason != "" {
				return reason
			}
			ids[instance.ID] = true
		}
	}
	return ""
}

// validateInstance 要求物品描述清楚、交互区间有效，且使用受控的手臂标签。
func validateInstance(instance objectInstance, data *input, duration *float64) string {
	if !embodiedcaption.HasText(instance.Name) || !embodiedcaption.HasText(instance.Description) || len(instance.Interactions) == 0 {
		return "invalid_annotation_instance"
	}
	for _, item := range instance.Interactions {
		if !item.ValidIn(data.Input, duration) {
			return "invalid_annotation_time"
		}
		if !embodiedcaption.HasText(item.Evidence) {
			return "invalid_annotation_evidence"
		}
		switch item.Arm {
		case "left_arm", "right_arm", "both_arms", "unknown":
		default:
			return "invalid_annotation_arm"
		}
	}
	return ""
}
