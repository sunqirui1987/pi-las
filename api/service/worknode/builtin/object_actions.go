// 本文件定义同一条视频先识别交互物品、再标注动作时序的两步节点。
package builtin

import (
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/actiontimeline"
	"github.com/sunqirui1987/pi-las/api/service/operator/embodiedcaption/objectrecognition"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
)

// objectActionsV2 将物品识别结果作为当前 Episode 的动作提示，保留两步结果。
func objectActionsV2() worknode.Definition {
	return worknode.Definition{
		Ref:  worknode.Ref{ID: "object_actions", Version: 2},
		Name: "物品识别与动作时序标注",
		Spec: worknode.Spec{
			Steps: []worknode.Step{
				{
					OperatorID: objectrecognition.Definition().ID,
					Source:     worknode.SourceEpisode,
					Output:     "objects",
				},
				{
					OperatorID: actiontimeline.Definition().ID,
					Source:     worknode.SourcePrevious,
					Field:      "objects",
					Target:     "/prompt_context",
					Output:     "actions",
				},
			},
		},
	}
}
