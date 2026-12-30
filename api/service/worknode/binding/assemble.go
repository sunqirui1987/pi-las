// 本文件只处理已编译的同条字段，媒体由任务服务按固定授权读取。
package binding

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operatortask"
	"github.com/sunqirui1987/pi-las/api/service/worknode/video"
)

// selectedValue 保留已验证的结构化类型，只有声明为文本的值才重新编码为 JSON 字符串。
func selectedValue(text, kind, path string) (json.RawMessage, error) {
	if kind == "" || kind == "string" || kind == TextType {
		if path != "" {
			return nil, domain.Problem("INVALID_INPUT", "path", "文本不支持选择子字段")
		}
		return json.Marshal(text)
	}
	if !operator.UniqueJSON([]byte(text)) {
		return nil, domain.Problem("INVALID_INPUT", "path", "所选字段不是有效的结构化结果")
	}
	if path == "" {
		return []byte(text), nil
	}
	value, err := SelectJSON(text, path, "json")
	return []byte(value), err
}

// Assemble 按模板组装一次业务输入，预检与提交共用。不把未选中的上游字段交给消费者。
func Assemble(template operator.WorkflowTemplate, call operatortask.EpisodeCall, step entity.WorkflowRunStep, steps []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall) (json.RawMessage, error) {
	var root json.RawMessage
	for _, input := range call.Bindings {
		field, found := operator.LookupField(template.Inputs, input.Field.Path)
		if !found {
			return nil, FieldError(input.Field, "输入契约已经变化")
		}
		value := json.RawMessage(input.Value)
		if input.Position != 0 {
			raw, err := DependencyValue(input, call, step, steps, calls)
			if err != nil {
				return nil, err
			}
			value = raw
			if input.Transform != "" {
				if field.Convert == nil || field.Accepts != input.Transform {
					return nil, FieldError(field, "转换规则已失效")
				}
				value, err = field.Convert(value)
				if err != nil {
					return nil, FieldError(field, "无法转换上游结果")
				}
			}
		}
		if !field.Check(value) {
			return nil, FieldError(field, "实际结果与契约不匹配")
		}
		encoded, err := assignValue(root, field.Path, value)
		if err != nil {
			return nil, FieldError(field, "无法写入目标字段")
		}
		root = encoded
	}
	if len(root) == 0 {
		root = []byte("{}")
	}
	if len(root) > operator.MaxTaskData {
		return nil, domain.Problem("INVALID_INPUT", "data", "组装输入超过 512 KiB")
	}
	return root, nil
}

// DependencyValue 按稳定位置和范围校验同条结果，只有视频提示转换需要裁剪到下游窗口。
func DependencyValue(input operatortask.BoundField, call operatortask.EpisodeCall, step entity.WorkflowRunStep, steps []entity.WorkflowRunStep, calls map[int]operatortask.EpisodeCall) (json.RawMessage, error) {
	pos := input.Position
	if pos < 1 || pos >= step.Position || pos > len(steps) {
		return nil, FieldError(input.Field, "依赖位置无效")
	}
	prior := steps[pos-1]
	sameRun := prior.RunID == step.RunID && prior.WorkspaceID == step.WorkspaceID
	sameSource := prior.Position == pos && prior.NodeID+"/"+prior.OutputField == input.Identity
	if !sameRun || !sameSource || prior.Episode != step.Episode || prior.Status != "COMPLETED" {
		return nil, FieldError(input.Field, "本条记录缺少已提交的上游值")
	}
	source, exists := calls[pos]
	if !exists || source.Partial {
		return nil, FieldError(input.Field, "上游未合并")
	}
	text := prior.OutputText
	if input.Transform != "" && call.WindowEnd > 0 && source.Mapping.WindowKind != "" {
		selected, err := video.Context(text, call)
		if err != nil {
			return nil, err
		}
		text = selected
	}
	return selectedValue(text, source.Output.Type, input.Path)
}

// assignValue 仅按代码声明的对象路径写入原生值，数组以完整值绑定，保留整数精度。
func assignValue(root json.RawMessage, path string, value json.RawMessage) (json.RawMessage, error) {
	if path == "" {
		return value, nil
	}
	head, tail, more := strings.Cut(path[1:], "/")
	key := strings.ReplaceAll(strings.ReplaceAll(head, "~1", "/"), "~0", "~")
	fields := make(map[string]json.RawMessage)
	if len(root) > 0 {
		if err := json.Unmarshal(root, &fields); err != nil {
			return nil, err
		}
	}
	if more {
		nested, err := assignValue(fields[key], "/"+tail, value)
		if err != nil {
			return nil, err
		}
		value = nested
	}
	fields[key] = value
	return json.Marshal(fields)
}

// FieldError 只返回代码声明的字段名，不记录业务载荷。
func FieldError(field operator.Field, reason string) error {
	return domain.Problem("INVALID_INPUT", field.Path, fmt.Sprintf("%s %s", field.Label, reason))
}
