# 交互物品识别

算子 ID：`embodied_object_recognition`。`view` 指明双腕拼接（`dual_wrist`）、单路头戴（`head_mounted`）或单路固定机位（`fixed_camera`）。输出按类别和稳定实例编号组织物品，每次交互含时间区间、手臂标签和可见证据。

[definition.go](definition.go) 发布参数和[输入](examples/input.json)、[输出](examples/output.json)示例。[input.go](input.go) 校验场景参数，[prompt.go](prompt.go) 定义提示词，[output.go](output.go) 校验标注结果。[task.go](task.go) 将这些规则接入[共享执行流程](../README.md)。
