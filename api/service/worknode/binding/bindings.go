// Package binding 定义画布字段来源，校验声明与用户选择，不访问任务、录制或连接。
package binding

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

const (
	// SourceEpisode 读取当前 Episode 的公开索引。
	SourceEpisode = "episode"
	// SourceLiteral 使用用户填写的固定值。
	SourceLiteral = "literal"
)

// MaxBindingCharacters 限制画布固定值，算子仍按自身契约校验实际输入。
const MaxBindingCharacters = 16000

// TextType 是标注字段的存储类型。
const TextType = "text"

// ValidField 校验公开的输入或输出键。
func ValidField(value string) bool {
	return fieldName.MatchString(value)
}

// fieldName 约束结果字段，使画布可精确定位冲突。
var fieldName = regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")

// Step 以稳定步骤键保存一个模板的字段选择。
type Step struct {
	Key      string  `json:"key"`
	Template string  `json:"template,omitempty"`
	Bindings []Input `json:"bindings"`
}

// Input 通过来源区分字段，只有固定值可传入带类型的 JSON。
type Input struct {
	Target       string          `json:"target"`
	Source       string          `json:"source"`
	Value        json.RawMessage `json:"value,omitempty"`
	NodeID       string          `json:"node_id,omitempty"`
	Output       string          `json:"output,omitempty"`
	Path         string          `json:"path,omitempty"`
	AnnotationID string          `json:"annotation_id,omitempty"`
	Camera       string          `json:"camera,omitempty"`
	First        bool            `json:"first_available,omitempty"`
}

// UnmarshalJSON 区分缺失的目标和显式根路径，拒绝重复字段与伪造来源。
func (b *Input) UnmarshalJSON(data []byte) error {
	// wire 仅用于解码字段，避免再次调用本方法。
	type wire Input
	var fields map[string]json.RawMessage
	if !operator.UniqueJSON(data) || json.Unmarshal(data, &fields) != nil {
		return fmt.Errorf("绑定必须是无重复键的 JSON 对象")
	}
	var decoded wire
	if json.Unmarshal(data, &decoded) != nil || len(fields["target"]) == 0 || string(fields["target"]) == "null" {
		return fmt.Errorf("绑定缺少有效目标")
	}
	allowed := []string{"source", "target"}
	switch decoded.Source {
	case "literal":
		allowed = append(allowed, "value")
	case "episode":
		allowed = append(allowed, "path")
	case "camera":
		allowed = append(allowed, "camera", "first_available")
	case "default_model":
	case "annotation":
		allowed = append(allowed, "annotation_id", "path")
	case "upstream":
		allowed = append(allowed, "node_id", "output", "path")
	default:
		return fmt.Errorf("不支持该绑定来源")
	}
	for k := range fields {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("绑定包含来源之外的字段")
		}
	}
	*b = Input(decoded)
	return nil
}

// Valid 校验参数和来源范围，上游连通性在运行范围确定后检查。
func (b Input) Valid() bool {
	if !operator.ValidPath(b.Target) || !operator.ValidPath(b.Path) {
		return false
	}
	switch b.Source {
	case "literal":
		if !operator.UniqueJSON(b.Value) {
			return false
		}
		var value string
		if len(b.Value) > 0 && b.Value[0] == '"' {
			return json.Unmarshal(b.Value, &value) == nil && utf8.RuneCountInString(value) <= MaxBindingCharacters
		}
		return utf8.RuneCount(b.Value) <= MaxBindingCharacters
	case "episode", "default_model":
		return true
	case "annotation":
		return len(b.AnnotationID) > 0 && len(b.AnnotationID) <= 256
	case "camera":
		if b.First {
			return b.Camera == ""
		}
		return strings.TrimSpace(b.Camera) != "" && len(b.Camera) <= 256
	case "upstream":
		return operator.ValidIdentifier(b.NodeID) && ValidField(b.Output)
	}
	return false
}

// CheckSelection 只接受声明过的可编辑目标，允许缺少必填项的草稿。
func CheckSelection(selected Step, templates []operator.WorkflowTemplate) error {
	schema := operator.WorkflowSchema{Templates: templates}
	t, ok := schema.Template(selected.Template)
	if !ok {
		if selected.Template == "" && len(selected.Bindings) == 0 {
			return nil
		}
		return fmt.Errorf("请选择已声明的模板")
	}
	seen := make(map[string]bool)
	for _, b := range selected.Bindings {
		f, found := operator.LookupField(t.Inputs, b.Target)
		if !found || f.Source == "constant" || seen[b.Target] {
			return fmt.Errorf("目标未声明、只读或重复")
		}
		for path := range seen {
			if strings.HasPrefix(path, b.Target+"/") || strings.HasPrefix(b.Target, path+"/") {
				return fmt.Errorf("不能同时设置父子字段")
			}
		}
		if (b.Source == "camera") != (f.Type == "video") || b.Source == "default_model" && f.Source != "default_model" {
			return fmt.Errorf("字段来源不适用")
		}
		seen[b.Target] = true
	}
	return nil
}
