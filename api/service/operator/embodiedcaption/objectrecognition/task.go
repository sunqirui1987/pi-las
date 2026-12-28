// Package objectrecognition 发布交互物品识别的实现及业务契约。
package objectrecognition

import (
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// input 只接收通用视频字段和交互物品识别的专属参数。
type input struct {
	embodiedcaption.Input
	View string `json:"view"`
}

// Definition 声明 embodied_object_recognition 及页面可直接编辑的输入示例。
func Definition() operator.TaskDefinition {
	definition := embodiedcaption.Definition("embodied_object_recognition", "交互物品识别", "对双腕拼接或单路头戴视频标注物品分类、稳定实例编号及交互区间。",
		"物品标注的 JSON 字符串：objects[] → category、instances[] → id、name、description、interactions[] → start、end、arm、evidence。")
	definition.Parameters = append(definition.Parameters, operator.Parameter{
		Name: "view", Type: "string", Required: true, Description: "双腕水平拼接（dual_wrist）或单路头戴（head_mounted）。",
	})
	definition.Example = embodiedcaption.ExampleInput(map[string]any{
		"view":  "head_mounted",
		"query": "仅标注可确认的物品交互。",
	})
	definition.ExampleOutput = embodiedcaption.ExampleResult(`{"objects":[{"category":"积木","instances":[{"id":"obj_001","name":"红色积木","description":"红色方块","interactions":[{"start":1,"end":4,"arm":"unknown","evidence":"夹具夹住积木并移向托盘"}]}]}]}`)
	return definition
}

// NewTask 装配本场景的标注规则、媒体检查及推理实现。
func NewTask(model embodiedcaption.VideoInference, resolver embodiedcaption.VideoResolver) operator.TaskExecutor {
	return embodiedcaption.NewTask[input](model, resolver, embodiedcaption.Scenario[input]{
		Instructions:    objectInstructions,
		Context:         promptContext,
		Validate:        validateView,
		ValidateSummary: validateObjects,
	})
}

// promptContext 将本场景输入交给模型，共用提示词边界由视频执行器控制。
func promptContext(data *input) string {
	return "视频视角：" + data.View + "。"
}

// validateView 确认模型能按明确的视角解读视频。
func validateView(data *input) error {
	if data.View != "head_mounted" && data.View != "dual_wrist" {
		return domain.Problem("INVALID_INPUT", "view", "请选择 head_mounted 或 dual_wrist")
	}
	return nil
}
