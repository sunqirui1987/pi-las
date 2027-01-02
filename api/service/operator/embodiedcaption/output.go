// 本文件维护跨场景共用的输出解码和时间边界。
package embodiedcaption

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Span 是原视频时间轴上的严格正长度区间，指针区分省略和合法的零秒。
type Span struct {
	Start *float64 `json:"start"`
	End   *float64 `json:"end"`
}

// ValidIn 校验区间落在客户指定的分析窗口和已知媒体时长内。
func (s Span) ValidIn(input Input, duration *float64) bool {
	return s.Start != nil && s.End != nil && *s.Start >= input.Start && *s.Start < *s.End &&
		(input.End == nil || *s.End <= *input.End) && (duration == nil || *s.End <= *duration)
}

// DecodeStrict 拒绝模型增加不属于当前场景的字段；调用方已检查 JSON 完整性。
func DecodeStrict(raw []byte, output any) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(output) == nil
}

// HasText 检查描述至少包含一个非空白字符。
func HasText(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0)
}

// modelKey 限制字段名，避免 encoding/json 将大小写不同的键解码到同一字段。值由各场景校验。
func modelKey(key string) bool {
	for _, c := range key {
		if c != '_' && (c < 'a' || c > 'z') {
			return false
		}
	}
	return key != ""
}

// DecodeSummary 读取完整 JSON 对象，规范化后按场景校验。
func DecodeSummary(value string, output *json.RawMessage) bool {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "{") || len(value) > operator.MaxTaskData || !utf8.ValidString(value) {
		return false
	}
	var compact bytes.Buffer
	if json.Compact(&compact, []byte(value)) != nil || !operator.UniqueJSONWithKeys(compact.Bytes(), modelKey) {
		return false
	}
	*output = compact.Bytes()
	return true
}

// invalidOutput 将已知的标注结果错误与外发结果未知区分，只记录安全分类。
func invalidOutput(reason string) error {
	message := annotationFailures[reason]
	if message == "" {
		message = "模型标注结果无法编码，请检查所选模型。"
	}
	err := errors.Join(domain.Problem("OPERATOR_OUTPUT_INVALID", "data", message), operator.ErrDispatchFinal)
	return logging.Diagnose(err, logging.Failure{Component: "operator", Operation: "validate_video_result", Reason: reason})
}

// annotationFailures 的文案只引用契约字段，不回显模型正文和视频参数。
var annotationFailures = map[string]string{
	"invalid_video_window":         "指定的分析区间超出了模型返回的视频时长。",
	"invalid_annotation_json":      "模型未返回唯一、完整且不超过 512 KiB 的 JSON 对象，请检查模型的结构化输出能力。",
	"invalid_annotation_structure": "模型返回的标注字段缺失、类型错误或包含额外字段，请检查模型和附加要求。",
	"invalid_annotation_time":      "标注时间不在视频区间内，或结束时间未晚于开始时间。",
	"invalid_annotation_size":      "动作分段超过 128 段或 64 KiB，请缩短标注区间。",
	"invalid_annotation_overlap":   "动作分段有重叠或顺序错误。",
	"invalid_annotation_action":    "动作名或说明为空或无效，动作名最多 128 字节，说明最多 1024 字节。",
	"invalid_annotation_subtask":   "动作分段缺少有效的 subtask 指令，或指令超过 1024 字节。",
	"invalid_annotation_category":  "物品类别为空、重复或缺少实例。",
	"invalid_annotation_id":        "物品实例编号重复或格式错误，应按 obj_001、obj_002 编号。",
	"invalid_annotation_instance":  "物品实例缺少名称、描述或交互记录。",
	"invalid_annotation_evidence":  "物品交互记录缺少可见证据。",
	"invalid_annotation_arm":       "交互记录的 arm 必须是 left_arm、right_arm、both_arms 或 unknown。",
	"invalid_annotation_order":     "SOP 分段未按开始时间排序。",
	"invalid_annotation_candidate": "SOP 分段描述没有与候选清单原文一致。",
}
