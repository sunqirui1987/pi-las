// Package soptimeline 发布候选 SOP 时序标注的实现及业务契约。
package soptimeline

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// input 只接收通用视频字段和候选 SOP 时序标注的专属参数。
type input struct {
	embodiedcaption.Input
	Candidates []string `json:"candidates"`
}

// Definition 声明 embodied_sop_timeline 及页面可直接编辑的输入示例。
func Definition() operator.TaskDefinition {
	definition := embodiedcaption.Definition("embodied_sop_timeline", "候选 SOP 时序标注", "在视频中定位给定候选任务实际发生的区间，忽略不匹配的动作。",
		"候选任务标注的 JSON 字符串：segments[]（start、end、description）；description 使用原候选描述。")
	definition.Parameters = append(definition.Parameters, operator.Parameter{
		Name: "candidates", Type: "string[]", Required: true, Description: "1 至 128 条互不重复的候选描述，每条最多 1000 字符。",
	})
	definition.Example = embodiedcaption.ExampleInput(map[string]any{
		"candidates": []string{
			"调整浅色圆柱垃圾桶在桌面上的位置",
			"从桌面夹起绿色塑料瓶",
			"将塑料瓶从一侧夹爪递交到另一侧夹爪",
			"松开夹爪并将塑料瓶投入桶内",
			"抓取透明长方形塑料盒",
			"松夹后塑料瓶落到桶外桌面",
		},
		"query": "在整段视频里逐条匹配候选动作。递交需看到另一侧夹爪接住同一物品；桶内投放与桶外掉落需能确认落点，落点被遮挡时不匹配这两条。重复发生的候选分别记录，忽略未发生的候选。",
	})
	definition.ExampleOutput = embodiedcaption.ExampleResult(`{"segments":[{"start":2,"end":6,"description":"调整浅色圆柱垃圾桶在桌面上的位置"},{"start":16,"end":18,"description":"从桌面夹起绿色塑料瓶"}]}`)
	return definition
}

// NewTask 装配本场景的标注规则、媒体检查及推理实现。
func NewTask(model embodiedcaption.VideoInference, resolver embodiedcaption.VideoResolver) operator.TaskExecutor {
	return embodiedcaption.NewTask[input](model, resolver, embodiedcaption.Scenario[input]{
		Instructions:    sopInstructions,
		Context:         promptContext,
		Validate:        validateCandidates,
		ValidateSummary: validateSOP,
	})
}

// promptContext 将本场景输入交给模型，共用提示词边界由视频执行器控制。
func promptContext(data *input) string {
	candidates, _ := json.Marshal(data.Candidates)
	return "候选 SOP 清单：" + string(candidates)
}

// validateCandidates 拒绝空清单、空白描述与重复项；候选文本原样交给模型。
func validateCandidates(data *input) error {
	if len(data.Candidates) == 0 || len(data.Candidates) > 128 {
		return domain.Problem("INVALID_INPUT", "candidates", "请提供 1 至 128 条候选描述")
	}
	seen := make(map[string]bool, len(data.Candidates))
	for _, candidate := range data.Candidates {
		if strings.TrimSpace(candidate) == "" || strings.TrimSpace(candidate) != candidate || utf8.RuneCountInString(candidate) > 1000 || seen[candidate] {
			return domain.Problem("INVALID_INPUT", "candidates", "候选描述须非空、首尾无空白、不重复且每条最多 1000 字符")
		}
		seen[candidate] = true
	}
	return nil
}
