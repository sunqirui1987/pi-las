// 本文件定义节点可声明的输入映射与平台提供的数据集适配器。
package worknode

import (
	"regexp"
	"slices"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Spec 是工作节点的步骤与对流程公开的参数名。
type Spec struct {
	Parameters []string `json:"parameters"`
	Steps      []Step   `json:"steps"`
}

const (
	// SourceEpisode 按算子契约读取当前 Episode。
	SourceEpisode = "episode"
	// SourcePrevious 读取本节点在当前 Episode 中已提交的输出。
	SourcePrevious = "previous"
	// SourceParameter 读取画布为此实例填写的参数。
	SourceParameter = "parameter"
	// SourceLiteral 使用代码中声明的固定值。
	SourceLiteral = "literal"
)

// Step 固定算子 ID 并描述如何读取输入、保存结果。
type Step struct {
	// Select 是默认来源上的 JSON Pointer，读取公开 Episode 或前一步的结构化子字段。
	Select     string `json:"select,omitempty"`
	OperatorID string `json:"operator_id"`
	Source     string `json:"source"`
	Field      string `json:"field,omitempty"`
	Text       string `json:"text,omitempty"`
	Output     string `json:"output"`
}

// MaxSteps 限制一个工作节点的子任务规模。
const MaxSteps = 8

// MaxBindingCharacters 限制画布固定值和参数，算子仍按自身契约校验实际输入。
const MaxBindingCharacters = 16000

// TextType 是标注字段的存储类型。
const TextType = "text"

// FieldContract 声明已接入数据集的算子步骤在画布上的输入与输出类型。
type FieldContract struct {
	OperatorName   string `json:"operator_name"`
	JSONType       string `json:"json_type,omitempty"`
	ActionSegments bool   `json:"action_segments,omitempty"`
	View           bool   `json:"view,omitempty"`
	Candidates     bool   `json:"candidates,omitempty"`
	Prompt         bool   `json:"prompt,omitempty"`
	Context        bool   `json:"-"`
	Output         string `json:"output"`
	InputType      string `json:"input_type"`
	OutputType     string `json:"output_type"`
	InputRequired  bool   `json:"input_required"`
	OutputMayEmpty bool   `json:"output_may_be_empty"`
}

// Contract 从注册契约推导映射，视频外发必须显式声明片段通道。
func Contract(def operator.TaskDefinition, output string) FieldContract {
	field := FieldContract{
		OperatorName:   def.Name,
		Output:         output,
		OutputType:     TextType,
		InputRequired:  def.InputType != "null",
		OutputMayEmpty: true,
		ActionSegments: def.EpisodeMapping.ActionSegments,
	}
	switch {
	case def.EpisodeVideo && def.ExternalData != "" && def.Dependency.Connection == operator.ModelConnection:
		field.InputType = "video"
		for _, param := range def.Parameters {
			switch param.Name {
			case "view":
				field.View = true
			case "candidates":
				field.Candidates = true
			case "query":
				field.Prompt = true
			case "prompt_context":
				field.Prompt = true
				field.Context = true
			}
		}
	case def.EpisodeVideo:
		return field
	case def.InputType == "string":
		field.InputType = TextType
	default:
		switch def.InputType {
		case "object", "array", "number", "integer", "boolean", "null":
			field.InputType = "json"
			field.JSONType = def.InputType
		}
	}
	return field
}

// ExecutionRevision 返回允许复用的本地执行修订；修改算子或适配时同步升级。
func ExecutionRevision(def operator.TaskDefinition) string {
	if def.ExternalData != "" || !def.EpisodeMapping.Reusable || def.Dependency.ConfigRevision == "" {
		return ""
	}
	return def.Dependency.ConfigRevision + "/" + def.InputType + "-v2"
}

// ValidField 校验公开的输入或输出键。
func ValidField(value string) bool {
	return fieldName.MatchString(value)
}

// fieldName 约束自定义参数和结果字段，使画布可精确定位冲突。
var fieldName = regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")

// systemNode 用已登记算子ID衍生唯一的默认工作节点。
func systemNode(task operator.TaskDefinition) Detail {
	step := Step{OperatorID: task.ID, Source: SourceEpisode, Output: task.ID}
	if ValidField(task.EpisodeMapping.Output) {
		step.Output = task.EpisodeMapping.Output
	} else if !ValidField(task.ID) {
		step.Output = "result"
	}
	item := Detail{
		Summary: Summary{
			Ref:   Ref{ID: "system:" + task.ID, Version: 1},
			Name:  task.Name,
			Steps: 1,
		},
		Spec:   Spec{Parameters: []string{}, Steps: []Step{step}},
		Fields: []FieldContract{Contract(task, step.Output)},
	}
	if item.Fields[0].InputType == "" {
		item.BlockedBy = "算子未声明可用的输入契约"
	} else {
		item.Ready = true
	}
	return item
}

// compileDefinition 在启动阶段拒绝重复输出、前向引用和不支持的输入映射。
func compileDefinition(def Definition, operators map[string]operator.TaskDefinition) (Detail, error) {
	if !ValidField(def.ID) || def.Version < 1 || def.Version > 1<<30 || strings.TrimSpace(def.Name) == "" || len([]rune(def.Name)) > 80 {
		return Detail{}, domain.Problem("INVALID_INPUT", "node_id", "检查节点标识、版本与名称")
	}
	spec := def.Spec
	if len(spec.Steps) == 0 || len(spec.Steps) > MaxSteps || len(spec.Parameters) > MaxSteps {
		return Detail{}, domain.Problem("INVALID_INPUT", "steps", "每个节点需要一至八个步骤，最多八个参数")
	}
	fields := make([]FieldContract, 0, len(spec.Steps))
	parameters := make(map[string]bool)
	for _, name := range spec.Parameters {
		if !fieldName.MatchString(name) || parameters[name] {
			return Detail{}, domain.Problem("INVALID_INPUT", "parameters", "参数必须是唯一的小写英文字段名")
		}
		parameters[name] = true
	}
	outputs := make(map[string]bool)
	for _, step := range spec.Steps {
		if !fieldName.MatchString(step.Output) || outputs[step.Output] {
			return Detail{}, domain.Problem("INVALID_INPUT", "output", "结果必须是唯一的小写英文字段名")
		}
		if step.Select != "" && (!validPointer(step.Select) || (step.Source != SourceEpisode && step.Source != SourcePrevious)) {
			return Detail{}, domain.Problem("INVALID_INPUT", "select", "字段路径必须指向当前 Episode 或前一步的 JSON 子字段")
		}
		if !validSource(step, parameters, outputs) {
			return Detail{}, domain.Problem("INVALID_INPUT", "source", "请选择逐条映射、固定值、已声明参数或前一步输出")
		}
		op, ok := operators[step.OperatorID]
		if !ok {
			return Detail{}, domain.Problem("INVALID_INPUT", "operator_id", "算子未登记："+step.OperatorID)
		}
		field := Contract(op, step.Output)
		if field.InputType == "" || (field.InputType == "video" && !field.Prompt && step.Source != SourceEpisode) {
			return Detail{}, domain.Problem("INVALID_INPUT", "steps", "算子不支持此输入来源："+step.Output)
		}
		fields = append(fields, field)
		outputs[step.Output] = true
	}
	return Detail{
		Summary: Summary{
			Ref:   def.Ref,
			Name:  def.Name,
			Steps: len(spec.Steps),
			Ready: true,
		},
		Spec: Spec{
			Parameters: append([]string{}, spec.Parameters...),
			Steps:      slices.Clone(spec.Steps),
		},
		Fields: fields,
	}, nil
}

// validSource 只允许静态配置指定字段，不执行脚本或表达式。
func validSource(step Step, parameters, outputs map[string]bool) bool {
	switch step.Source {
	case SourceEpisode:
		return step.Field == "" && step.Text == ""
	case SourceLiteral:
		return step.Field == "" && strings.TrimSpace(step.Text) != "" && len([]rune(step.Text)) <= MaxBindingCharacters
	case SourceParameter:
		return parameters[step.Field] && step.Text == ""
	case SourcePrevious:
		return outputs[step.Field] && step.Text == ""
	}
	return false
}
