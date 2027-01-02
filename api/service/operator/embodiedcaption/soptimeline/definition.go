// Package soptimeline 声明候选 SOP 时序标注的公开契约与执行依赖。
package soptimeline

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

// Definition 声明候选 SOP 时序标注的场景参数、标注结果和工作节点映射。
func Definition() operator.TaskDefinition {
	return operator.TaskDefinition{
		Workflow: workflowSchema(),
		TaskSummary: operator.TaskSummary{
			ID:          "embodied_sop_timeline",
			Name:        "候选 SOP 时序标注",
			Category:    "视频理解",
			Icon:        "video",
			Description: "定位给定操作步骤的起止时间。人工确认后可用作子任务指令，供分段训练。",
		},
		TaskInput: operator.TaskInput{
			InputType: "object",
			InputHint: embodiedcaption.InputHint,
			Parameters: embodiedcaption.Parameters(operator.Parameter{
				Name:        "candidates",
				Type:        "string[]",
				Required:    true,
				Description: "1 至 128 条互不重复的候选描述，每条最多 1000 字符。",
			}),
		},
		TaskOutput: operator.TaskOutput{
			OutputHint:      "候选任务标注的 JSON 字符串：segments[]（start、end、description）；description 使用原候选描述。",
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
				ConfigRevision: embodiedcaption.PolicyRevision,
			},
			ModelField:   "model_name",
			EpisodeVideo: true,
			EpisodeMapping: operator.EpisodeMapping{
				WindowKind: "sop",
			},
		},
	}
}
