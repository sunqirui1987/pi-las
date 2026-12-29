# 候选 SOP 时序标注

算子 ID：`embodied_sop_timeline`。输入为视频和非空、无重复的候选任务清单。输出标注匹配任务在原视频上的发生区间，描述沿用原候选文本；没有匹配则返回空列表。

[definition.go](definition.go) 发布参数和[输入](examples/input.json)、[输出](examples/output.json)示例。[input.go](input.go) 校验场景参数，[prompt.go](prompt.go) 定义提示词，[output.go](output.go) 校验标注结果。[task.go](task.go) 将这些规则接入[共享执行流程](../README.md)。
