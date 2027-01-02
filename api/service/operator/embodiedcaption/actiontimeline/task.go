// 本文件将输入、提示词和输出校验绑定到视频执行器。
package actiontimeline

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// NewTask 装配本场景的标注规则、媒体检查及推理实现。
func NewTask(model embodiedcaption.VideoInference, resolver modelconnection.VideoResolver) operator.TaskExecutor {
	return embodiedcaption.NewTask[input](model, resolver, embodiedcaption.Scenario[input]{
		Instructions:    actionInstructions,
		OutputFormat:    actionFormat,
		Context:         promptContext,
		Validate:        validateContext,
		ValidateSummary: validateActions,
	})
}
