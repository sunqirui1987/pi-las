// Package objectrecognition 声明交互物品识别的公开契约与执行依赖。
package objectrecognition

import (
	_ "embed"
	"encoding/json"

	"github.com/sunqirui1987/pi-las/api/service/operator"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption"
)

//go:embed examples/input.json
var inputExample string

//go:embed examples/output.json
var outputExample string

// Definition 声明交互物品识别的场景参数、标注结果和工作节点映射。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		Workflow: workflowSchema(),
		TaskSummary: operator.TaskSummary{
			ID:          "embodied_object_recognition",
			Name:        "交互物品识别",
			Category:    "视频理解",
			Icon:        "video",
			Description: "识别交互物品、实例和接触区间。按物品筛选示范，或提取指定时间的交互标签。",
		},
		TaskInput: operator.TaskInput{
			InputType: "object",
			InputHint: embodiedcaption.InputHint,
			Parameters: embodiedcaption.Parameters(operator.Parameter{
				Name:        "view",
				Type:        "string",
				Required:    true,
				Description: "双腕水平拼接（dual_wrist）、单路头戴（head_mounted）或单路固定机位（fixed_camera）。",
			}),
		},
		TaskOutput: operator.TaskOutput{
			OutputHint:      "物品标注的 JSON 字符串：objects[] → category、instances[] → id、name、description、interactions[] → start、end、arm、evidence。",
			JSONResultField: "final_summary",
		},
		ExamplePair: operator.ExamplePair{
			ExampleInput:  json.RawMessage(inputExample),
			ExampleOutput: embodiedcaption.ExampleResult(outputExample),
		},
		ExternalData:   embodiedcaption.ExternalData,
		ExternalAction: "发送并运行",
		TaskExecution: operator.TaskExecution{
			Dependency: operator.Dependency{
				Connection:     operator.ModelConnection,
				ConfigRevision: embodiedcaption.PolicyRevision + "-fixed-camera-zh-v1",
			},
			ModelField:   "model_name",
			EpisodeVideo: true,
			EpisodeMapping: operator.EpisodeMapping{
				WindowKind: "objects",
			},
		},
	}
}
