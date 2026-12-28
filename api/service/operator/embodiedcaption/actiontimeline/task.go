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
	definition := embodiedcaption.Definition("embodied_action_timeline", "动作时序标注", "分析第一人称视频，生成任务描述、动作区间和 skill 标签。",
		"动作标注的 JSON 字符串：task_description 和 segments[]（start、end、skill、description）。")
	definition.Parameters = append(definition.Parameters, operator.Parameter{
		Name: "prompt_context", Type: "string", Required: false, Description: "补充技能词表或已有物品实例编号。",
	})
	definition.Example = embodiedcaption.ExampleInput(map[string]any{
		"prompt_context": "技能词表：Reach（接近）、Pick（拿起）、Move（移动）、Place（放置）、Release（松开）。",
		"query":          "按画面证据标注红色积木的操作；忽略等待和无关物体。",
	})
	definition.ExampleOutput = embodiedcaption.ExampleResult(`{"task_description":"将红色积木放入右侧托盘。","segments":[{"start":1,"end":2,"skill":"Pick","description":"夹住红色积木"},{"start":2,"end":4,"skill":"Move","description":"移向右侧托盘"},{"start":4,"end":5,"skill":"Place","description":"将积木放进托盘"}]}`)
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
