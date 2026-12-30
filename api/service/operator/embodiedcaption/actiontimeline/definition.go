// Package actiontimeline 声明动作时序标注的公开契约与执行依赖。
package actiontimeline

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

// Definition 声明动作时序标注的场景参数、标注结果和工作节点映射。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		Workflow: workflowSchema(),
		TaskSummary: operator.TaskSummary{
			ID:          "embodied_action_timeline",
			Name:        "动作时序标注",
			Category:    "视频理解",
			Icon:        "video",
			Description: "分析操作视频，生成任务描述、动作区间和 skill 标签。",
		},
		TaskInput: operator.TaskInput{
			InputType: "object",
			InputHint: embodiedcaption.InputHint,
			Parameters: embodiedcaption.Parameters(operator.Parameter{
				Name:        "prompt_context",
				Type:        "string",
				Description: "补充技能词表或已有物品实例编号。",
			}),
		},
		TaskOutput: operator.TaskOutput{
			OutputHint:      "动作标注的 JSON 字符串：task_description 和 segments[]（start、end、skill、description）。",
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
				ConfigRevision: embodiedcaption.PolicyRevision + "-all-views",
			},
			ModelField:   "model_name",
			EpisodeVideo: true,
			EpisodeMapping: operator.EpisodeMapping{
				WindowKind:     "actions",
				ActionSegments: true,
			},
		},
	}
}
