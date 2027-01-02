// 本文件由动作时序标注算子声明可绑定输入、对外结果和业务语义。
package actiontimeline

import (
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// workflowSchema 固定动作时序标注的字段顺序、默认来源和可供下游选择的结果路径。
func workflowSchema() *operator.WorkflowSchema {
	inputs := append(embodiedcaption.VideoFields(),
		operator.Field{Path: "/reasoning_effort", Label: "推理强度", Type: "string", Enum: []string{"minimal", "low", "medium", "high"}},
		operator.Field{Path: "/query", Label: "附加要求", Type: "string", Max: 16000},
		operator.Field{
			Path:     "/prompt_context",
			Label:    "物品或技能提示",
			Type:     "string",
			Semantic: "object_prompt.v1",
			Max:      16000,
			Accepts:  "objects.v1",
			Convert:  promptFromObjects,
		},
	)
	outputs := []operator.Field{
		{Label: "动作时序标注结果", Type: "object", Semantic: "actions.v1"},
		{Path: "/task_description", Label: "任务描述", Type: "string"},
		{
			Path:     "/segments",
			Label:    "动作分段（每段含子任务指令）",
			Type:     "array",
			Item:     "object",
			Semantic: "action_segments.v1",
			Required: true,
		},
	}
	return &operator.WorkflowSchema{
		Version: 2,
		Templates: []operator.WorkflowTemplate{{
			ID:      "run",
			Name:    "动作时序标注",
			Inputs:  inputs,
			Outputs: outputs,
		}},
	}
}

// promptFromObjects 仅将已验证且按当前窗口裁剪的上游摘要作为提示，保留用户单独填写的业务参数。
func promptFromObjects(raw json.RawMessage) (json.RawMessage, error) {
	return json.Marshal(string(raw))
}
