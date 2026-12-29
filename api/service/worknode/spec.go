// 本文件定义节点可声明的输入映射与平台提供的数据集适配器。
package worknode

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/helloworld"
)

// Spec 是工作节点的步骤与对流程公开的参数名。
type Spec struct {
	Parameters []string `json:"parameters"`
	Steps      []Step   `json:"steps"`
}

// Step 固定算子ID并描述如何读取输入、保存结果。
type Step struct {
	OperatorID string `json:"operator_id"`
	Source     string `json:"source"`
	Field      string `json:"field,omitempty"`
	Text       string `json:"text,omitempty"`
	Output     string `json:"output"`
}

// MaxSteps 限制一个工作节点的子任务规模。
const MaxSteps = 8

// TextAdapter 是首个可运行的字符串映射，产出可在 Episode 查看的一条文本。
const TextAdapter = "hello_world"

// TextType 是当前 Episode 适配器唯一公开的字段类型。
const TextType = "text"

// FieldContract 声明已接入数据集的算子步骤在画布上的输入与输出类型。
type FieldContract struct {
	Output         string `json:"output"`
	InputType      string `json:"input_type"`
	OutputType     string `json:"output_type"`
	InputRequired  bool   `json:"input_required"`
	OutputMayEmpty bool   `json:"output_may_be_empty"`
}

// fieldContracts 由服务端推导适配器契约，客户端不能把草稿改成另一种输入类型。
func fieldContracts(spec Spec) []FieldContract {
	fields := make([]FieldContract, 0, len(spec.Steps))
	for _, step := range spec.Steps {
		if supports(step) {
			fields = append(fields, FieldContract{Output: step.Output, InputType: TextType, OutputType: TextType,
				InputRequired: true, OutputMayEmpty: true})
		}
	}
	return fields
}

// ExecutionRevision 返回允许复用的本地执行修订；修改算子或适配时同步升级。
func ExecutionRevision(id string) string {
	if id == TextAdapter {
		return helloworld.ExecutionRevision + "/text-v1"
	}
	return ""
}

// ValidField 校验公开的输入或输出键。
func ValidField(value string) bool {
	return fieldName.MatchString(value)
}

// fieldName 约束自定义参数和结果字段，使画布可精确定位冲突。
var fieldName = regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")

// systemNode 用已登记算子ID衍生唯一的默认工作节点。
func systemNode(task operator.TaskSummary, available bool) Detail {
	step := Step{OperatorID: task.ID, Source: "episode", Output: task.ID}
	if task.ID == TextAdapter {
		step.Output = "greeting"
	}
	item := Detail{Summary: Summary{Ref: Ref{ID: "system:" + task.ID, Version: 1},
		Name: task.Name, System: true, Steps: 1}, Spec: Spec{Parameters: []string{}, Steps: []Step{step}}}
	item.Fields = fieldContracts(item.Spec)
	switch {
	case !supports(step):
		item.BlockedBy = "数据集适配尚未开放"
	case !available:
		item.BlockedBy = "算子待验证"
	default:
		item.Ready = true
	}
	return item
}

// supports 区分已支持的数据集适配与仅能查看的系统包装。
func supports(step Step) bool {
	return step.OperatorID == TextAdapter
}

// available 读取ID的实时资格并限制可执行适配器。
func (s *Service) available(ctx context.Context, workspace string, step Step) (bool, error) {
	if !supports(step) {
		return false, nil
	}
	return s.qualification.Available(ctx, workspace, step.OperatorID)
}

// validate 校验声明顺序；草稿可暂不填全，发布要求每步都可映射和运行。
func (s *Service) validate(ctx context.Context, workspace string, spec Spec, publish bool) error {
	if len(spec.Steps) > MaxSteps || len(spec.Parameters) > MaxSteps || (publish && len(spec.Steps) == 0) {
		return domain.Problem("INVALID_INPUT", "steps", "每个节点最多八个步骤和八个参数，发布时至少需要一个步骤")
	}
	if !publish {
		return nil
	}
	parameters := make(map[string]bool)
	for _, name := range spec.Parameters {
		if !fieldName.MatchString(name) || parameters[name] {
			return domain.Problem("INVALID_INPUT", "parameters", "参数必须是唯一的小写英文字段名")
		}
		parameters[name] = true
	}
	outputs := make(map[string]bool)
	for _, step := range spec.Steps {
		if !fieldName.MatchString(step.Output) || outputs[step.Output] {
			return domain.Problem("INVALID_INPUT", "output", "结果必须是唯一的小写英文字段名")
		}
		if !validSource(step, parameters, outputs) {
			return domain.Problem("INVALID_INPUT", "source", "请选择 Episode 编号、非空文本、已声明参数或前一步输出")
		}
		available, err := s.available(ctx, workspace, step)
		if err != nil {
			return err
		}
		if !available {
			return domain.Problem("NO_ALLOWED_ROUTE", "steps", "算子待验证或未接入数据集")
		}
		outputs[step.Output] = true
	}
	return nil
}

// validSource 只允许静态配置指定字段，不执行脚本或表达式。
func validSource(step Step, parameters, outputs map[string]bool) bool {
	switch step.Source {
	case "episode":
		return step.Field == "" && step.Text == ""
	case "literal":
		return step.Field == "" && ValidText(step.Text)
	case "parameter":
		return parameters[step.Field] && step.Text == ""
	case "previous":
		return outputs[step.Field] && step.Text == ""
	}
	return false
}

// ValidText 对齐本地算子的字符串上下限。
func ValidText(value string) bool {
	return strings.TrimSpace(value) != "" && len([]rune(value)) <= 80
}

// DecodeTextResult 把单项字符串数组映射为可浏览的结果字段。
func DecodeTextResult(data json.RawMessage) (string, error) {
	var items []*string
	if err := json.Unmarshal(data, &items); err != nil || len(items) != 1 || items[0] == nil || len([]rune(*items[0])) > 88 {
		return "", domain.Problem("OPERATOR_OUTPUT_INVALID", "output", "算子未返回可回填的文本")
	}
	return *items[0], nil
}
