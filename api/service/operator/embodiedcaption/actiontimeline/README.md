# 动作时序标注

算子 ID：`embodied_action_timeline`。输入为视频和可选技能词表或物品上下文。输出包含任务概述，以及按原视频秒数排序且互不重叠的动作区间，每段都有技能标签、观察描述和非空的子任务指令 `subtask`。默认用简体中文生成任务概述、动作名、观察描述和子任务指令。调用方提供技能词表时保留匹配标签的原文。技能名最多 128 个 UTF-8 字节，说明和指令各最多 1024 个 UTF-8 字节，分段数组最多 128 段且不超过 64 KiB。无可辨认动作时返回空数组。缺失指令的非空动作段会使整个回执以 `OPERATOR_OUTPUT_INVALID` 失败。

[definition.go](definition.go) 发布参数和[输入](examples/input.json)、[输出](examples/output.json)示例。[input.go](input.go) 校验场景参数，[prompt.go](prompt.go) 定义提示词，[output.go](output.go) 校验标注结果。[task.go](task.go) 将这些规则接入[共享执行流程](../README.md)。
