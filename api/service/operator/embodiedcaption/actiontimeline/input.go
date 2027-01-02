// 本文件定义场景输入、附加提示词和受理规则。
package actiontimeline

import (
	"encoding/json"
	"unicode/utf8"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

// input 只接收通用视频字段和动作时序标注的专属参数。
type input struct {
	embodiedcaption.Input
	PromptContext string `json:"prompt_context"`
}

// promptContext 将本场景输入交给模型，共用提示词边界由视频执行器控制。
func promptContext(data *input) string {
	context := ""
	if data.PromptContext != "" {
		encoded, _ := json.Marshal(data.PromptContext)
		context = "物品信息或动作词表：" + string(encoded)
	}
	return context
}

// validateContext 限制附加词表的长度，避免用业务上下文挤占模型请求。
func validateContext(data *input) error {
	if utf8.RuneCountInString(data.PromptContext) > 32000 {
		return domain.Problem("INVALID_INPUT", "prompt_context", "技能词表不得超过 32000 字符")
	}
	return nil
}
