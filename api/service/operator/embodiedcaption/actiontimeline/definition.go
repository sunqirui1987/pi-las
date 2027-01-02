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
			Description: "按动作切分示范，生成可校对的子任务指令。训练时按帧读取当前步骤，保留实测控制目标。",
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
			OutputHint:      "解析 final_summary 后读取 task_description 和 segments。任务描述、动作说明和子任务指令使用简体中文。每段包含 start、end、skill、description 和 subtask。可选 subtask_start 表示指令提前生效的秒数，省略时使用 start。指令持续到下一条或示范结束。技能名默认用中文，命中指定词表时保留原标签。没有可辨认动作时 segments 为空数组。",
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
				ConfigRevision: embodiedcaption.PolicyRevision + "-continuous-subtask-zh-v3",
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
