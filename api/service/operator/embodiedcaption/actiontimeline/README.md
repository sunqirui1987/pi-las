# 动作时序标注

算子 ID：`embodied_action_timeline`。输入为视频和可选技能词表或物品上下文。输出包含任务概述，以及按原视频秒数排序且互不重叠的动作区间，每段有技能标签和描述。

[definition.go](definition.go) 发布参数和[输入](examples/input.json)、[输出](examples/output.json)示例。[input.go](input.go) 校验场景参数，[prompt.go](prompt.go) 定义提示词，[output.go](output.go) 校验标注结果。[task.go](task.go) 将这些规则接入[共享执行流程](../README.md)。
