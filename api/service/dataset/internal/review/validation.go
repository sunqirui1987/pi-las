// Package review 校验标注轨道和人工校对值，不读取录制或写入数据集。
package review

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset/internal/formats/lerobot"
)

// ManualTimeline 是人工创建的轨道标识，不能冒用算子身份。
const ManualTimeline = "manual/actions"

// IsAction 使用字段声明及可独立识别的动作摘要确定轨道来源。
func IsAction(item lerobot.Annotation) bool {
	if item.Kind != "" {
		return item.Kind == "actions"
	}
	var value struct {
		Task     string          `json:"task_description"`
		Segments json.RawMessage `json:"segments"`
	}
	return json.Unmarshal([]byte(item.Text), &value) == nil && value.Task != "" && value.Segments != nil
}

// reviewSpan 校验人工填写的时间窗和候选说明，允许合法的空列表。
type reviewSpan struct {
	Subtask     string   `json:"subtask"`
	Start       *float64 `json:"start"`
	End         *float64 `json:"end"`
	Description string   `json:"description"`
	Arm         string   `json:"arm"`
	Evidence    string   `json:"evidence"`
}

// valid 要求秒数在该条播放区间内，零秒起点有效。
func (span reviewSpan) valid(seconds float64) bool {
	return span.Start != nil && span.End != nil && *span.Start >= 0 && *span.Start < *span.End && *span.End <= seconds
}

// reviewValue 只检查与标注业务相关的字段，不解释自定义算子文本。
type reviewValue struct {
	Task     string       `json:"task_description"`
	Segments []reviewSpan `json:"segments"`
	Objects  []struct {
		Category  string `json:"category"`
		Instances []struct {
			ID           string       `json:"id"`
			Name         string       `json:"name"`
			Description  string       `json:"description"`
			Interactions []reviewSpan `json:"interactions"`
		} `json:"instances"`
	} `json:"objects"`
}

// reviewedObjectID 与交互物品识别约定的编号保持一致。
var reviewedObjectID = regexp.MustCompile(`^obj_[0-9]{3,}$`)

// ValidateCorrection 保留原结构，拒绝非法时间、重复实例或破坏下游解析的修改。
func ValidateCorrection(item lerobot.Annotation, text string, duration float64) error {
	invalid := domain.Problem("INVALID_INPUT", "text", "请检查标注格式、物品编号、时间范围和必填字段")
	if text == "" || len(text) > 64<<10 || strings.ContainsRune(text, 0) {
		return invalid
	}
	// 自定义算子允许文本。结构化输出校对后应保留顶层集合类型。
	original := strings.TrimSpace(item.Text)
	if json.Valid([]byte(original)) && (original[0] == '{' || original[0] == '[') && text[0] != original[0] {
		return invalid
	}
	var before, after reviewValue
	if json.Unmarshal([]byte(item.Text), &before) != nil {
		if json.Valid([]byte(item.Text)) && !json.Valid([]byte(text)) {
			return invalid
		}
		return nil
	}
	if json.Unmarshal([]byte(text), &after) != nil {
		return invalid
	}
	// 人工建轨时原录制可能没有任务，允许留空，已有任务和算子描述不能清空。
	if IsAction(item) && strings.TrimSpace(after.Task) == "" && (item.ID != ManualTimeline || strings.TrimSpace(before.Task) != "") {
		return invalid
	}
	if before.Segments != nil {
		if after.Segments == nil {
			return invalid
		}
		previous := 0.0
		for _, span := range after.Segments {
			hasInstruction := IsAction(item) && strings.TrimSpace(span.Subtask) != ""
			if !span.valid(duration) || *span.Start < previous || (!hasInstruction && strings.TrimSpace(span.Description) == "") {
				return invalid
			}
			previous = *span.Start
		}
	}
	if before.Objects == nil {
		return nil
	}
	if after.Objects == nil {
		return invalid
	}
	ids := make(map[string]bool)
	categories := make(map[string]bool)
	for _, group := range after.Objects {
		name := strings.TrimSpace(group.Category)
		if name == "" || categories[name] || len(group.Instances) == 0 {
			return invalid
		}
		categories[name] = true
		for _, obj := range group.Instances {
			if ids[obj.ID] || !reviewedObjectID.MatchString(obj.ID) || strings.TrimSpace(obj.Name) == "" || strings.TrimSpace(obj.Description) == "" || len(obj.Interactions) == 0 {
				return invalid
			}
			ids[obj.ID] = true
			for _, span := range obj.Interactions {
				if !span.valid(duration) || strings.TrimSpace(span.Evidence) == "" || !slices.Contains([]string{"left_arm", "right_arm", "both_arms", "unknown"}, span.Arm) {
					return invalid
				}
			}
		}
	}
	return nil
}

// NeedsInspection 检查空白值及明确为空的物品或分段集合。
func NeedsInspection(text string) bool {
	var value reviewValue
	return strings.TrimSpace(text) == "" || json.Unmarshal([]byte(text), &value) == nil && (value.Objects != nil && len(value.Objects) == 0 || value.Segments != nil && len(value.Segments) == 0)
}

// TrainingAlert 识别质检结论及数据预检中明确的异常。缺少检查结果不代表已通过。
func TrainingAlert(item lerobot.Annotation) bool {
	switch item.OperatorID {
	case "embodied_annotation_quality_check":
		verdict := item.Text
		if item.ValueType == "object" {
			var result struct {
				Verdict string `json:"verdict"`
			}
			if json.Unmarshal([]byte(item.Text), &result) != nil {
				return true
			}
			verdict = result.Verdict
		}
		return verdict == "REJECT" || verdict == "REVIEW"
	case "las_embodied_precheck":
		return precheckAlert(item)
	}
	return false
}

// precheckResult 只读取工作流允许保存的检查状态和汇总，不使用模型返回的地址。
type precheckResult struct {
	Items []struct {
		Status string `json:"status"`
	} `json:"items"`
	Summary map[string]int `json:"summary"`
}

// precheckAlert 同时支持节点选取整份报告和仅选检查项的情形。
func precheckAlert(item lerobot.Annotation) bool {
	var report struct {
		Checks []precheckResult `json:"preset_checks"`
	}
	var err error
	if item.ValueType == "array" {
		err = json.Unmarshal([]byte(item.Text), &report.Checks)
	} else {
		err = json.Unmarshal([]byte(item.Text), &report)
	}
	if err != nil || len(report.Checks) == 0 {
		return true
	}
	for _, check := range report.Checks {
		for _, key := range []string{"flagged_count", "review_count", "error_count", "not_evaluated_count"} {
			if check.Summary[key] > 0 {
				return true
			}
		}
		for _, result := range check.Items {
			if result.Status != "passed" {
				return true
			}
		}
	}
	return false
}
