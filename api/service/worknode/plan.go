// 本文件按单个节点的定义遍历 Episode，固定步骤、输入来源和执行依赖。
package worknode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
)

// InputBinding 按步骤输出键指定数据来源和视频片段参数。
type InputBinding struct {
	Camera     string   `json:"camera,omitempty"`
	Model      string   `json:"model,omitempty"`
	View       string   `json:"view,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
	Source     string   `json:"source"`
	NodeID     string   `json:"node_id,omitempty"`
	Field      string   `json:"field,omitempty"`
	Text       string   `json:"text,omitempty"`
}

// Instance 固定当前卡片使用的定义版本及覆盖值，不包含画布布局。
type Instance struct {
	ID         string
	Ref        Ref
	Name       string
	Spec       Spec
	Bindings   map[string]InputBinding
	Parameters map[string]string
}

// Binding 以定义为默认来源，画布实例可按输入键覆盖。
func (n Instance) Binding(step Step) InputBinding {
	if binding, ok := n.Bindings[step.Output]; ok {
		return binding
	}
	return InputBinding{Source: step.Source, Field: step.Field, Text: step.Text}
}

// Plan 只在本次预检中累计结果和按 Episode 隔离的字段位置。
type Plan struct {
	Steps     []entity.WorkflowRunStep
	Calls     map[int]operatortask.EpisodeCall
	positions map[int64]map[string]int
	operators map[string]boundOperator
}

// boundOperator 在同一次预检中只解析一次实现和连接。
type boundOperator struct {
	entry   operator.Registration
	binding operatortask.ExecutionBinding
}

// NewPlan 为已通过运行规模检查的节点准备有序步骤。
func NewPlan(count int) *Plan {
	return &Plan{
		Steps:     make([]entity.WorkflowRunStep, 0, count),
		Calls:     make(map[int]operatortask.EpisodeCall, count),
		positions: make(map[int64]map[string]int),
		operators: make(map[string]boundOperator),
	}
}

// AppendNode 为每条 Episode 按定义顺序固定子任务，仅允许引用本条已有的字段。
func (s *Service) AppendNode(ctx context.Context, workspace string, plan *Plan, node Instance, samples []dataset.PreviewSample) error {
	for _, step := range node.Spec.Steps {
		if _, found := plan.operators[step.OperatorID]; found {
			continue
		}
		entry, binding, err := s.tasks.WorkflowOperator(ctx, workspace, step.OperatorID)
		if err != nil {
			return err
		}
		plan.operators[step.OperatorID] = boundOperator{entry: entry, binding: binding}
	}
	for _, sample := range samples {
		episode := sample.Episode.Index
		if plan.positions[episode] == nil {
			plan.positions[episode] = make(map[string]int)
		}
		for _, step := range node.Spec.Steps {
			bound := plan.operators[step.OperatorID]
			compiled, call, err := compileStep(node, sample, step, plan.positions[episode], bound.entry, bound.binding)
			if err != nil {
				var problem *domain.Error
				if errors.As(err, &problem) {
					message := fmt.Sprintf("Episode %d · %s：%s", episode, step.Output, problem.Message)
					return domain.Problem(problem.Code, problem.Field, message)
				}
				return err
			}
			compiled.Position = len(plan.Steps) + 1
			plan.Calls[compiled.Position] = call
			plan.Steps = append(plan.Steps, compiled)
			plan.positions[episode][node.ID+"/"+step.Output] = compiled.Position
		}
	}
	return nil
}

// compileStep 解析静态值，记录动态字段的位置和稳定来源。
func compileStep(node Instance, sample dataset.PreviewSample, step Step, positions map[string]int, entry operator.Registration, state operatortask.ExecutionBinding) (entity.WorkflowRunStep, operatortask.EpisodeCall, error) {
	binding := node.Binding(step)
	def := entry.Definition
	contract := Contract(def, step.Output)
	call := operatortask.EpisodeCall{
		Kind:        contract.InputType,
		InputType:   def.InputType,
		Mapping:     def.EpisodeMapping,
		Operator:    def.ID,
		Config:      def.Dependency.ConfigRevision,
		Connection:  state.Revision,
		External:    def.ExternalData,
		ResultField: def.JSONResultField,
	}
	if binding.Source == step.Source {
		call.Select = step.Select
	}
	result := entity.WorkflowRunStep{
		Episode:       sample.Episode.Index,
		NodeID:        node.ID,
		NodeName:      node.Name,
		OperatorID:    step.OperatorID,
		OutputField:   step.Output,
		Status:        stepPending,
		InputSource:   binding.Source,
		InputField:    binding.Field,
		Execution:     ExecutionRevision(def),
		RecipeID:      node.Ref.ID,
		RecipeVersion: node.Ref.Version,
	}
	if call.Select != "" {
		result.InputField += call.Select
	}
	switch binding.Source {
	case SourceEpisode:
		if call.Select != "" {
			raw, err := json.Marshal(sample.Episode)
			if err != nil {
				return result, call, err
			}
			result.InputText = string(raw)
			break
		}
		value, err := EpisodeInput(sample, def)
		if err != nil {
			return result, call, err
		}
		result.InputText = value
	case SourceLiteral:
		result.InputText = binding.Text
	case SourceParameter:
		result.InputText = node.Parameters[binding.Field]
	case "annotation":
		for _, annotation := range sample.Annotations {
			if annotation.ID == binding.Field {
				result.InputText = annotation.Text
				break
			}
		}
	case SourcePrevious:
		result.Previous = positions[node.ID+"/"+binding.Field]
	case "upstream":
		result.InputField = binding.NodeID + "/" + binding.Field
		result.Previous = positions[result.InputField]
	}
	hasVideoOptions := binding.Camera != "" || binding.Model != ""
	if (call.Kind != "video" && hasVideoOptions) || (!contract.View && binding.View != "") || (!contract.Candidates && len(binding.Candidates) > 0) {
		return result, call, domain.Problem("INVALID_INPUT", "source", "步骤包含算子未声明的视频参数")
	}
	if call.Kind == "video" {
		if !contract.Prompt && binding.Source != SourceEpisode {
			return result, call, domain.Problem("INVALID_INPUT", "source", "该视频算子不接受补充提示")
		}
		camera, _, err := dataset.WorkflowCamera(sample, binding.Camera)
		if err != nil {
			return result, call, err
		}
		call.Camera = camera
		call.Model = strings.TrimSpace(binding.Model)
		if call.Model == "" {
			call.Model = state.DefaultModel
		}
		call.Context = contract.Context
		if contract.View {
			call.View = binding.View
			if call.View == "" {
				call.View = "fixed_camera"
			}
		}
		if contract.Candidates {
			for _, candidate := range binding.Candidates {
				if value := strings.TrimSpace(candidate); value != "" {
					call.Candidates = append(call.Candidates, value)
				}
			}
			if len(call.Candidates) == 0 {
				call.Candidates = sample.Episode.Tasks
			}
		}
	}
	if result.Previous == 0 && binding.Source != SourceEpisode && strings.TrimSpace(result.InputText) == "" {
		return result, call, domain.Problem("INVALID_INPUT", "source", "缺少输入字段或有效内容")
	}
	// 动态来源到执行时才有值，视频的模型和场景参数仍须提前校验。
	if result.Previous == 0 || call.Kind == "video" {
		checkCall := call
		if result.Previous != 0 {
			checkCall.Select = ""
		}
		data, err := stepPayload(checkCall, result.InputText)
		if err != nil {
			return result, call, err
		}
		if err := call.Validate(entry, data); err != nil {
			return result, call, err
		}
	}
	return result, call, nil
}

// videoParameters 仅允许声明的模型参数，媒体正文始终由后台装配。
type videoParameters struct {
	Model      string   `json:"model_name"`
	Query      string   `json:"query,omitempty"`
	Context    string   `json:"prompt_context,omitempty"`
	View       string   `json:"view,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
}

// stepPayload 预检与派发共用转换，使用已固定的同条上游值。
func stepPayload(call operatortask.EpisodeCall, text string) (json.RawMessage, error) {
	if call.Select != "" {
		value, err := selectJSON(text, call.Select, call.Kind)
		if err != nil {
			return nil, err
		}
		text = value
	}
	switch call.Kind {
	case TextType:
		return json.Marshal(text)
	case "json":
		return json.RawMessage(text), nil
	case "video":
		data := videoParameters{Model: call.Model, View: call.View, Candidates: call.Candidates}
		if call.Context {
			data.Context = text
		} else {
			data.Query = text
		}
		return json.Marshal(data)
	default:
		return nil, domain.Problem("INVALID_INPUT", "steps", "算子输入契约不可用")
	}
}

// stepOutput 保留算子声明的摘要或完整 JSON，限制单条标注为 64 KiB。
func stepOutput(call operatortask.EpisodeCall, data json.RawMessage) (string, error) {
	invalid := domain.Problem("OPERATOR_OUTPUT_INVALID", "output", "结果缺少有效摘要或超出标注限制")
	data = bytes.TrimSpace(data)
	if !json.Valid(data) {
		return "", invalid
	}
	text := string(data)
	if call.Mapping.SingleText {
		var items []*string
		if json.Unmarshal(data, &items) != nil || len(items) != 1 || items[0] == nil {
			return "", invalid
		}
		text = *items[0]
	} else if call.ResultField != "" {
		var fields map[string]json.RawMessage
		var summary *string
		if json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields[call.ResultField], &summary) != nil {
			return "", invalid
		}
		if summary == nil || !json.Valid([]byte(*summary)) {
			return "", invalid
		}
		text = *summary
	} else if data[0] == '"' {
		if json.Unmarshal(data, &text) != nil {
			return "", invalid
		}
	}
	if len(text) > 64<<10 || strings.ContainsRune(text, 0) {
		return "", invalid
	}
	return text, nil
}
