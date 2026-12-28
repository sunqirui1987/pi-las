# 动作时序标注

算子 ID：`embodied_action_timeline`。输入为视频和可选技能词表或物品上下文。输出包含任务概述，以及按原视频秒数排序且互不重叠的动作区间，每段有技能标签和描述。

[task.go](task.go) 声明参数、示例并装配任务；[prompt.go](prompt.go) 定义标注指令；[summary.go](summary.go) 校验输出。修改标注规则时同步三处；媒体与模型调用复用[共享流程](../README.md)。
