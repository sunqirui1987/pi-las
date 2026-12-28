// 本文件维护跨场景共用的输出解码和时间边界。
package embodiedcaption

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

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
	return strings.TrimSpace(value) != ""
}

// jsonFence 支持模型常见的 JSON 围栏回复，拒绝混入正文。
var jsonFence = regexp.MustCompile("(?s)^```(?:json)?[ \\t]*\\r?\\n(.*)\\r?\\n```$")

// decodeSummary 读取完整 JSON 对象，规范化后按场景校验。
func decodeSummary(value string, output *json.RawMessage) bool {
	value = strings.TrimSpace(value)
	if match := jsonFence.FindStringSubmatch(value); match != nil {
		value = strings.TrimSpace(match[1])
	}
	if !strings.HasPrefix(value, "{") || len(value) > operator.MaxTaskData {
		return false
	}
	var compact bytes.Buffer
	if json.Compact(&compact, []byte(value)) != nil {
		return false
	}
	*output = compact.Bytes()
	return true
}

// invalidOutput 将已知的标注结果错误与外发结果未知区分，只记录安全分类。
func invalidOutput(reason string) error {
	err := errors.Join(domain.Problem("OPERATOR_OUTPUT_INVALID", "data", "模型输出不符合算子契约"), operator.ErrDispatchFinal)
	return logging.Diagnose(err, logging.Failure{Component: "operator", Operation: "validate_video_result", Reason: reason})
}
