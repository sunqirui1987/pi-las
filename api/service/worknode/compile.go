// 本文件把字段选择编译为不可由客户端指定的位置，所有依赖局限于同一 Episode。
package worknode

import (
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode/binding"
)

// compileStep 固定输入字段、依赖修订及输出类型。静态输入在整条运行入队之前完成业务校验。
func compileStep(node Instance, sample dataset.PreviewSample, step Step, positions map[string]int, entry operator.Registration, state operatortask.ExecutionBinding, calls map[int]operatortask.EpisodeCall, batch bool) (entity.WorkflowRunStep, operatortask.EpisodeCall, error) {
	def := entry.Definition
	selected := node.Selection(step)
	result := entity.WorkflowRunStep{
		Episode:       sample.Episode.Index,
		NodeID:        node.ID,
		NodeName:      node.Name,
		OperatorID:    step.OperatorID,
		OutputField:   step.Output,
		Status:        stepPending,
		InputSource:   "fields",
		Execution:     ExecutionRevision(def),
		RecipeID:      node.Ref.ID,
		RecipeVersion: node.Ref.Version,
	}
	call := operatortask.EpisodeCall{
		Key:         step.Key,
		Kind:        "json",
		InputType:   def.InputType,
		Mapping:     def.EpisodeMapping,
		Operator:    def.ID,
		Config:      def.Dependency.ConfigRevision,
		Connection:  state.Revision,
		External:    def.ExternalData,
		ResultField: def.JSONResultField,
	}
	template, ok := def.Workflow.Template(selected.Template)
	if !ok || len(template.Outputs) == 0 {
		return result, call, domain.Problem("INVALID_INPUT", "template", "请选择执行模板")
	}
	if err := binding.CheckSelection(selected, def.Workflow.Templates); err != nil {
		return result, call, domain.Problem("INVALID_INPUT", "bindings", err.Error())
	}
	call.SchemaVersion = def.Workflow.Version
	call.Template = template.ID
	call.Output = template.Outputs[0]
	call.Outputs = template.Outputs
	result.InputField = template.ID
	dynamic := false
	for _, field := range template.Inputs {
		input := binding.Input{Target: field.Path, Source: field.Source, Path: field.Select}
		for _, choice := range selected.Bindings {
			if choice.Target == field.Path {
				input = choice
			}
		}
		if input.Source == "" || input.Source == "constant" {
			if len(field.Default) == 0 {
				if field.Required {
					return result, call, binding.FieldError(field, "尚未绑定")
				}
				continue
			}
			input.Source = binding.SourceLiteral
			input.Value = field.Default
		}
		if input.Source == "camera" {
			camera, seconds, err := dataset.WorkflowCamera(sample, input.Camera)
			if err != nil {
				return result, call, err
			}
			if def.Dependency.Connection == operator.LASConnection {
				if _, err := dataset.SampleVideo(sample, camera); err != nil {
					return result, call, err
				}
			}
			call.Kind = "video"
			call.Camera = camera
			call.Seconds = seconds
			call.PerEpisode = true
			continue
		}
		bound := operatortask.BoundField{Field: field, Source: input.Source, Path: input.Path}
		// 函数仅从运行中已校验的版本取出，不能序列化或信任来自画布的转换器。
		bound.Field.Convert = nil
		bound.Field.Validate = nil
		bound.Field.Default = nil
		perEpisode := false
		switch input.Source {
		case "upstream":
			bound.Identity = input.NodeID + "/" + input.Output
			bound.Position = positions[bound.Identity]
			previous, exists := calls[bound.Position]
			if !exists || bound.Position == 0 {
				return result, call, binding.FieldError(field, "上游字段不存在")
			}
			source, found := operator.LookupField(previous.Outputs, input.Path)
			if !found {
				return result, call, binding.FieldError(field, "上游未声明所选路径")
			}
			if field.Accepts != "" && source.Semantic == field.Accepts {
				bound.Transform = field.Accepts
			} else if !compatible(source, field) {
				return result, call, binding.FieldError(field, "上游类型或语义不匹配，请选择对应子字段")
			}
			if field.PerEpisode && call.Camera != "" && previous.Camera != "" && (call.Camera != previous.Camera || call.Seconds != previous.Seconds) {
				return result, call, binding.FieldError(field, "上游机位或时间轴不一致")
			}
			perEpisode = previous.PerEpisode
			dynamic = true
		default:
			raw, err := binding.StaticValue(sample, def, state, input)
			if err != nil {
				return result, call, err
			}
			if !field.Check(raw) {
				return result, call, binding.FieldError(field, "值类型、枚举或长度不符合声明")
			}
			bound.Value = string(raw)
			bound.Identity = input.AnnotationID
			perEpisode = input.Source == binding.SourceEpisode || input.Source == "annotation"
		}
		if batch && field.PerEpisode && !perEpisode {
			return result, call, binding.FieldError(field, "批量运行需要逐条绑定，不能重复外发固定样本")
		}
		call.PerEpisode = call.PerEpisode || perEpisode
		call.Bindings = append(call.Bindings, bound)
	}
	if !dynamic {
		payload, err := binding.Assemble(template, call, result, nil, nil)
		if err != nil {
			return result, call, err
		}
		if err := call.Validate(entry, payload); err != nil {
			return result, call, err
		}
	}
	return result, call, nil
}

// compatible 仅允许形状和语义一致的值，整数到数值是唯一隐式扩展。
func compatible(source, target operator.Field) bool {
	if source.Type != target.Type && !(source.Type == "integer" && target.Type == "number") {
		return false
	}
	if source.Item != "" && target.Item != "" && source.Item != target.Item {
		return false
	}
	if target.Semantic != "" && source.Semantic != target.Semantic && target.Type != "string" {
		return false
	}
	return true
}
