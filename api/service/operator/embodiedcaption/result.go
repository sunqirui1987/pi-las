// 本文件校验模型输出，正式发布只能包含符合 v1 契约的标注。
package embodiedcaption

import (
	"encoding/json"
	"io"
	"math"
	"regexp"
	"strings"
	"unicode"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// unavailableVideo 匹配参考评测项目中报告未取得视频的回答。
var unavailableVideo = regexp.MustCompile(`(?i)未检测到.{0,20}视频|没有可分析的视频|未提供.{0,20}视频|未收到.{0,20}视频|无法访问视频|no video (was |is )?(provided|attached|available)|only (contains? )?text`)

// segment 是一个可见动作，时间从输入 Episode 视频的零秒起算。
type segment struct {
	Start       *float64 `json:"start"`
	End         *float64 `json:"end"`
	Skill       string   `json:"skill"`
	Object      string   `json:"object,omitempty"`
	Description string   `json:"description"`
}

// annotation 只包含受控的任务描述与动作时间线。
type annotation struct {
	TaskDescription string    `json:"task_description"`
	Segments        []segment `json:"segments"`
}

// parseAnnotation 拒绝未完成、字段缺失以及超出当前片段的时间；允许无可见动作。
func parseAnnotation(content string, duration float64) (annotation, error) {
	var result annotation
	decoder := json.NewDecoder(strings.NewReader(annotationJSON(content)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return annotation{}, invalidOutput()
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return annotation{}, invalidOutput()
	}
	if !validText(result.TaskDescription, 4096) || result.Segments == nil || len(result.Segments) > 128 {
		return annotation{}, invalidOutput()
	}
	if len(result.Segments) == 0 && unavailableVideo.MatchString(result.TaskDescription) {
		return annotation{}, invalidOutput()
	}
	previous := 0.0
	for _, step := range result.Segments {
		if step.Start == nil || step.End == nil || !validText(step.Skill, 128) || !validText(step.Description, 1024) {
			return annotation{}, invalidOutput()
		}
		if step.Object != "" && !validText(step.Object, 256) {
			return annotation{}, invalidOutput()
		}
		start, end := *step.Start, *step.End
		if math.IsNaN(start) || math.IsNaN(end) || start < previous || end <= start || end > duration+1e-6 {
			return annotation{}, invalidOutput()
		}
		previous = end
	}
	return result, nil
}

// annotationJSON 接受模型常见的单层 JSON 代码围栏，正文和额外输出仍由严格解码拒绝。
func annotationJSON(content string) string {
	content = strings.TrimSpace(content)
	if !strings.HasSuffix(content, "```") {
		return content
	}
	firstLine, body, found := strings.Cut(content, "\n")
	if found && (strings.TrimSpace(firstLine) == "```json" || strings.TrimSpace(firstLine) == "```") {
		return strings.TrimSuffix(body, "```")
	}
	return content
}

// validText 防止空字段、控制字符和过长结果进入数据集。
func validText(value string, maxBytes int) bool {
	return strings.TrimSpace(value) != "" && len(value) <= maxBytes && !strings.ContainsFunc(value, unicode.IsControl)
}

// invalidOutput 不包含模型生成的原文。
func invalidOutput() error {
	return domain.Problem("MODEL_OUTPUT_INVALID", "", "模型未返回有效的任务描述和动作时间线")
}
