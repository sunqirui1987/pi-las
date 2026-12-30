// 本文件定义画布字段来源，校验声明与用户选择，不访问任务、录制或连接。
package worknode

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// StepBinding 以稳定步骤键保存一个模板的字段选择。
type StepBinding struct {
	Key      string         `json:"key"`
	Template string         `json:"template,omitempty"`
	Bindings []InputBinding `json:"bindings"`
}

// InputBinding 通过来源区分字段，只有固定值可传入带类型的 JSON。
type InputBinding struct {
	Target       string          `json:"target"`
	Source       string          `json:"source"`
	Value        json.RawMessage `json:"value,omitempty"`
	NodeID       string          `json:"node_id,omitempty"`
	Output       string          `json:"output,omitempty"`
	StepKey      string          `json:"step_key,omitempty"`
	Path         string          `json:"path,omitempty"`
	Parameter    string          `json:"parameter,omitempty"`
	AnnotationID string          `json:"annotation_id,omitempty"`
	Camera       string          `json:"camera,omitempty"`
	First        bool            `json:"first_available,omitempty"`
}

// UnmarshalJSON 区分缺失的目标和显式根路径，拒绝重复字段与伪造来源。
func (b *InputBinding) UnmarshalJSON(data []byte) error {
	// wire 仅用于解码字段，避免再次调用本方法。
	type wire InputBinding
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
	case "previous":
		allowed = append(allowed, "step_key", "output", "path")
	case "parameter":
		allowed = append(allowed, "parameter")
	default:
		return fmt.Errorf("不支持该绑定来源")
	}
	for k := range fields {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("绑定包含来源之外的字段")
		}
	}
	*b = InputBinding(decoded)
	return nil
}

// Valid 校验参数和来源范围，上游连通性在运行范围确定后检查。
func (b InputBinding) Valid(parameters []string, previous map[string]string) bool {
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
	case "previous":
		return b.Output != "" && previous[b.StepKey] == b.Output
	case "parameter":
		return slices.Contains(parameters, b.Parameter)
	case "upstream":
		return operator.ValidIdentifier(b.NodeID) && ValidField(b.Output)
	}
	return false
}

// Selection 返回当前步骤的选择，组合定义可提供前一步、参数或固定值作为默认输入。
func (n Instance) Selection(step Step) StepBinding {
	selected := StepBinding{Key: step.Key}
	for _, item := range n.Steps {
		if item.Key == step.Key {
			selected = item
		}
	}
	if step.Source == SourceEpisode && step.Select == "" {
		return selected
	}
	b := InputBinding{Source: step.Source, Path: step.Select}
	switch step.Source {
	case SourcePrevious:
		b.Output = step.Field
		for _, prior := range n.Spec.Steps {
			if prior.Output == step.Field {
				b.StepKey = prior.Key
			}
		}
	case SourceParameter:
		b.Parameter = step.Field
	case SourceLiteral:
		value, err := json.Marshal(step.Text)
		if err != nil {
			panic("无法编码已发布的固定文本")
		}
		b.Value = value
	}
	b.Target = step.Target
	for _, v := range selected.Bindings {
		if v.Target == b.Target {
			return selected
		}
	}
	selected.Bindings = append(slices.Clone(selected.Bindings), b)
	return selected
}

// CheckSelection 只接受声明过的可编辑目标，允许缺少必填项的草稿。
func CheckSelection(selected StepBinding, templates []operator.WorkflowTemplate) error {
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
