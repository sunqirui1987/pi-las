# 候选 SOP 时序标注

算子 ID：`embodied_sop_timeline`。输入为视频和非空、无重复的候选任务清单。输出标注匹配任务在原视频上的发生区间，描述沿用原候选文本；没有匹配则返回空列表。

[task.go](task.go) 声明参数、示例并校验候选清单；[prompt.go](prompt.go) 定义匹配规则；[summary.go](summary.go) 校验候选文本、时间范围和顺序。媒体与模型调用复用[共享流程](../README.md)。
