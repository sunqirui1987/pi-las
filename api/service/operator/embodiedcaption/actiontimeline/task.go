// Package actiontimeline 发布动作时序标注的实现及业务契约。
package actiontimeline

import (
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// input 只接收通用视频字段和动作时序标注的专属参数。
type input struct {
	embodiedcaption.Input
	PromptContext string `json:"prompt_context"`
}

// Definition 声明 embodied_action_timeline 及页面可直接编辑的输入示例。
func Definition() operator.TaskDefinition {
	definition := embodiedcaption.Definition("embodied_action_timeline", "动作时序标注", "分析操作视频，生成任务描述、动作区间和 skill 标签。",
		"动作标注的 JSON 字符串：task_description 和 segments[]（start、end、skill、description）。")
	definition.EpisodeMapping.ActionSegments = true
	definition.Dependency.ConfigRevision += "-all-views"
	definition.Parameters = append(definition.Parameters, operator.Parameter{
		Name: "prompt_context", Type: "string", Required: false, Description: "补充技能词表或已有物品实例编号。",
	})
	definition.Example = embodiedcaption.ExampleInput(map[string]any{
		"prompt_context": "技能词表：Pick（夹取并抬离桌面）、Move（调整垃圾桶位置或搬运物品）、Handover（同一物品从一侧夹爪转交另一侧）、Drop（松夹后物品自由下落）。",
		"query":          "沿原视频时间轴标注整段视频中双臂清理桌面的可确认动作，关注浅色圆柱垃圾桶、塑料瓶和透明塑料盒。区分夹取、搬运、递交和松夹；写清物品可见特征与参与的夹爪。仅在能看清落点时写明落入桶内或落到桶外；被遮挡时注明落点不明。跳过等待、无物移动和回位，不输出 None。",
	})
	definition.ExampleOutput = embodiedcaption.ExampleResult(`{"task_description":"双臂先调整垃圾桶位置，再依次夹取和投放桌面物品。","segments":[{"start":2,"end":6,"skill":"Move","description":"画面右侧夹爪带动浅色圆柱垃圾桶在桌面移动。"},{"start":16,"end":18,"skill":"Pick","description":"画面左侧夹爪夹住绿色塑料瓶并将其抬离桌面。"}]}`)
	return definition
}

// NewTask 装配本场景的标注规则、媒体检查及推理实现。
func NewTask(model embodiedcaption.VideoInference, resolver embodiedcaption.VideoResolver) operator.TaskExecutor {
	return embodiedcaption.NewTask[input](model, resolver, embodiedcaption.Scenario[input]{
		Instructions:    actionInstructions,
		Context:         promptContext,
		Validate:        validateContext,
		ValidateSummary: validateActions,
	})
}

// promptContext 将本场景输入交给模型，共用提示词边界由视频执行器控制。
func promptContext(data *input) string {
	if data.PromptContext == "" {
		return ""
	}
	return "物品信息或动作词表：" + data.PromptContext
}

// validateContext 限制附加词表的长度，避免用业务上下文挤占模型请求。
func validateContext(data *input) error {
	if utf8.RuneCountInString(data.PromptContext) > 32000 {
		return domain.Problem("INVALID_INPUT", "prompt_context", "技能词表不得超过 32000 字符")
	}
	return nil
}
