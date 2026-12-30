// 本文件由交互物品识别算子声明可绑定输入、对外结果和业务语义。
package objectrecognition

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// workflowSchema 固定交互物品识别的字段顺序、默认来源和可供下游选择的结果路径。
func workflowSchema() *operator.WorkflowSchema {
	inputs := append(embodiedcaption.VideoFields(),
		operator.Field{Path: "/query", Label: "附加要求", Type: "string", Max: 16000},
		operator.Field{
			Path:    "/view",
			Label:   "视角",
			Type:    "string",
			Enum:    []string{"fixed_camera", "head_mounted"},
			Default: []byte(`"fixed_camera"`),
		},
	)
	outputs := []operator.Field{
		{Label: "交互物品识别结果", Type: "object", Semantic: "objects.v1"},
		{
			Path:     "/objects",
			Label:    "物品集合",
			Type:     "array",
			Item:     "object",
			Semantic: "object_list.v1",
			Required: true,
		},
	}
	return &operator.WorkflowSchema{
		Version: 2,
		Templates: []operator.WorkflowTemplate{{
			ID:      "run",
			Name:    "交互物品识别",
			Inputs:  inputs,
			Outputs: outputs,
		}},
	}
}
