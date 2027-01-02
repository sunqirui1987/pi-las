// 本文件将输入、提示词和输出校验绑定到视频执行器。
package objectrecognition

import (
	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
	"github.com/sunqirui1987/pi-las/api/service/operator/modelconnection"
)

// NewTask 装配本场景的标注规则、媒体检查及推理实现。
func NewTask(model embodiedcaption.VideoInference, resolver modelconnection.VideoResolver) operator.TaskExecutor {
	return embodiedcaption.NewTask[input](model, resolver, embodiedcaption.Scenario[input]{
		Instructions: objectInstructions,
		Context:      promptContext,
		Validate:     validateView,
		ValidateSummary: func(raw []byte, data *input, duration *float64) string {
			if !validateObjects(raw, data, duration) {
				return "invalid_annotation"
			}
			return ""
		},
	})
}
