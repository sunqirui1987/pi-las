# 交互物品识别

算子 ID：`embodied_object_recognition`。`view` 指明双腕拼接（`dual_wrist`）、单路头戴（`head_mounted`）或单路固定机位（`fixed_camera`）。输出按类别和稳定实例编号组织物品，每次交互含时间区间、手臂标签和可见证据。

[task.go](task.go) 声明参数、示例和视角约束；[prompt.go](prompt.go) 定义识别规则；[summary.go](summary.go) 校验实例唯一性、区间及证据。媒体与模型调用复用[共享流程](../README.md)。
