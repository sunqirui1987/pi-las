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
	Target string `json:"target,omitempty"`
	Key    string `json:"key"`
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

// FieldContract 只展示算子自己声明的模板和输出，不通过展示参数推断业务能力。
type FieldContract struct {
	Templates      []operator.WorkflowTemplate `json:"templates"`
	OperatorName   string                      `json:"operator_name"`
	Output         string                      `json:"output"`
	ActionSegments bool                        `json:"action_segments,omitempty"`
}

// Contract 将已发布模板分配给当前步骤，输出键由工作节点定义。
func Contract(def operator.TaskDefinition, output string) FieldContract {
	return FieldContract{
		OperatorName:   def.Name,
		Output:         output,
		Templates:      def.Workflow.Templates,
		ActionSegments: def.EpisodeMapping.ActionSegments,
	}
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
	step := Step{Key: "run", OperatorID: task.ID, Source: SourceEpisode, Output: task.ID}
	if ValidField(task.EpisodeMapping.Output) {
		step.Output = task.EpisodeMapping.Output
	} else if !ValidField(task.ID) {
		step.Output = "result"
	}
	item := Detail{
		Summary: Summary{
			Ref:   Ref{ID: "system:" + task.ID, Version: task.Workflow.Version},
			Name:  task.Name,
			Steps: 1,
		},
		Spec:   Spec{Parameters: []string{}, Steps: []Step{step}},
		Fields: []FieldContract{Contract(task, step.Output)},
	}
	if len(item.Fields[0].Templates) == 0 {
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
	spec.Steps = slices.Clone(spec.Steps)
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
	results := make(map[string][]operator.Field)
	keys := make(map[string]bool)
	for i, step := range spec.Steps {
		if step.Key == "" {
			step.Key = step.Output
			spec.Steps[i].Key = step.Key
		}
		if !ValidField(step.Key) || keys[step.Key] {
			return Detail{}, domain.Problem("INVALID_INPUT", "key", "步骤键无效或重复")
		}
		keys[step.Key] = true
		if !fieldName.MatchString(step.Output) || outputs[step.Output] {
			return Detail{}, domain.Problem("INVALID_INPUT", "output", "结果必须是唯一的小写英文字段名")
		}
		if step.Select != "" && (!operator.ValidPath(step.Select) || (step.Source != SourceEpisode && step.Source != SourcePrevious)) {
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
		if len(field.Templates) != 1 {
			return Detail{}, domain.Problem("INVALID_INPUT", "steps", "组合步骤需要固定唯一模板："+step.Output)
		}
		template := field.Templates[0]
		if step.Source != SourceEpisode || step.Select != "" {
			target, ok := operator.LookupField(template.Inputs, step.Target)
			if !ok || target.Source == "constant" || target.Type == "video" {
				return Detail{}, domain.Problem("INVALID_INPUT", "target", "未声明可绑定的目标："+step.Output)
			}
			if step.Source == SourcePrevious {
				source, ok := operator.LookupField(results[step.Field], step.Select)
				converts := target.Accepts != "" && target.Accepts == source.Semantic
				if !ok || !converts && !compatible(source, target) {
					return Detail{}, domain.Problem("INVALID_INPUT", "source", "组合步骤的结果类型不匹配："+step.Output)
				}
			}
		}
		results[step.Output] = template.Outputs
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
