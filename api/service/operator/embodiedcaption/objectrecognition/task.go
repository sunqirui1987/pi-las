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
	definition := embodiedcaption.Definition("embodied_object_recognition", "交互物品识别", "对双腕拼接、单路头戴或固定机位视频标注物品分类、稳定实例编号及交互区间。",
		"物品标注的 JSON 字符串：objects[] → category、instances[] → id、name、description、interactions[] → start、end、arm、evidence。")
	definition.Dependency.ConfigRevision += "-fixed-camera"
	definition.Parameters = append(definition.Parameters, operator.Parameter{
		Name: "view", Type: "string", Required: true, Description: "双腕水平拼接（dual_wrist）、单路头戴（head_mounted）或单路固定机位（fixed_camera）。",
	})
	definition.Example = embodiedcaption.ExampleInput(map[string]any{
		"view":  "fixed_camera",
		"query": "在固定单路画面中识别实际被夹爪操作的物品，重点区分浅色圆柱垃圾桶、各个塑料瓶和透明塑料盒。用可见颜色、瓶盖或标签区分同类实例；同一物品经双臂递交、掉落或再夹取仍使用原编号。分别记录可确认的接触、握持或位移区间和证据，无法判断机械臂时填 unknown。",
	})
	definition.ExampleOutput = embodiedcaption.ExampleResult(`{"objects":[{"category":"垃圾桶","instances":[{"id":"obj_001","name":"浅色圆柱垃圾桶","description":"圆柱形桶身，桶口边缘带浅紫色。","interactions":[{"start":2,"end":6,"arm":"right_arm","evidence":"画面右侧夹爪接触桶口附近并带动桶身移动。"}]}]}]}`)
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
	if data.View == "fixed_camera" {
		return "视频视角：单路固定机位（fixed_camera）。"
	}
	return "视频视角：" + data.View + "。"
}

// validateView 确认模型能按明确的视角解读视频。
func validateView(data *input) error {
	switch data.View {
	case "head_mounted", "dual_wrist", "fixed_camera":
		return nil
	default:
		return domain.Problem("INVALID_INPUT", "view", "请选择 head_mounted、dual_wrist 或 fixed_camera")
	}
}
