# 算子架构

[发布清单](builtin/tasks.go)为每个算子配对 `Definition` 和 `NewTask`。[目录](task_catalog.go)按工作台登记和代码实现的交集返回卡片与详情。[执行契约](task_executor.go)只负责输入校验、单次提交和原编号续查。[任务服务](../operatortask)负责授权、依赖、幂等、租约和恢复。

## 从定义找到实现

| 场景                                                      | 定义                                                             | 输入规则                                               | 输出规则                                                 | 成对示例                                               |
| --------------------------------------------------------- | ---------------------------------------------------------------- | ------------------------------------------------------ | -------------------------------------------------------- | ------------------------------------------------------ |
| [动作时序标注](embodiedcaption/actiontimeline/task.go)    | [definition.go](embodiedcaption/actiontimeline/definition.go)    | [input.go](embodiedcaption/actiontimeline/input.go)    | [output.go](embodiedcaption/actiontimeline/output.go)    | [examples](embodiedcaption/actiontimeline/examples)    |
| [交互物品识别](embodiedcaption/objectrecognition/task.go) | [definition.go](embodiedcaption/objectrecognition/definition.go) | [input.go](embodiedcaption/objectrecognition/input.go) | [output.go](embodiedcaption/objectrecognition/output.go) | [examples](embodiedcaption/objectrecognition/examples) |
| [候选 SOP 时序标注](embodiedcaption/soptimeline/task.go)  | [definition.go](embodiedcaption/soptimeline/definition.go)       | [input.go](embodiedcaption/soptimeline/input.go)       | [output.go](embodiedcaption/soptimeline/output.go)       | [examples](embodiedcaption/soptimeline/examples)       |
| [具身标注质检](embodiedcaption/annotationquality/task.go) | [definition.go](embodiedcaption/annotationquality/definition.go) | [input.go](embodiedcaption/annotationquality/input.go) | [output.go](embodiedcaption/annotationquality/output.go) | [examples](embodiedcaption/annotationquality/examples) |
| [隐私信息打码](las/privacy/task.go)                       | [definition.go](las/privacy/definition.go)                       | [input.go](las/privacy/input.go)                       | [output.go](las/privacy/output.go)                       | [examples](las/privacy/examples)                       |
| [具身数据预检](las/precheck/task.go)                      | [definition.go](las/precheck/definition.go)                      | [input.go](las/precheck/input.go)                      | [output.go](las/precheck/output.go)                      | [examples](las/precheck/examples)                      |
| [视觉深度估计](las/depth/task.go)                         | [definition.go](las/depth/definition.go)                         | [input.go](las/depth/input.go)                         | [output.go](las/depth/output.go)                         | [examples](las/depth/examples)                         |

## 控制台如何读取定义

[TaskDefinition](task_definition.go) 的公开字段与[前端目录类型](../../../frontend/src/adapters/operators/catalog.ts)一一对应。服务端将嵌入结构展开成扁平 JSON。

- `TaskSummary` 提供卡片。按 `TaskInput.Parameters` 的顺序渲染参数表，`format` 指定提交前检查。服务端执行最终校验。
- `TaskOutput` 指定结果说明、摘要字段和报告类型。未选择报告时展示 JSON。报告组件只接收展示类型与结果数据。
- `ExamplePair` 将输入与对应输出放在一起。单模板使用 `examples/input.json` 和 `examples/output.json`。多模板按模板名建子目录，参考[质检模板](embodiedcaption/annotationquality/examples.go)。首项同时作为默认示例。
- `SetupHint`、`Limits`、`VideoDemo`、`ExternalData` 和 `ExternalAction` 分别决定接入提示、限制、样片与确认弹窗。多模板用 `show_video` 选择是否展示样片。
- `TaskExecution` 不序列化。模型默认值仅写入示例副本。任务服务另附待填写的模型字段。

[迁移](../../migration/migration.go)只校验发布声明并登记 ID。[网关](../../cmd/internal/gateway/gateway.go)装配业务实现并离线校验示例。视频标注与质检复用[模型协议](embodiedcaption/chatcompletions/README.md)，LAS 场景复用[异步执行器](las/task.go)。各场景显式提供自己的规则。

## 扩展方式

[新增算子与组合工作节点](../worknode/README.md)包含目录示例、登记入口、数据集映射和离线验收。

- **同协议的新模型**：用请求的 `model_name` 指定已配置连接支持的模型，提交时检查连接。默认模型只填充界面示例。
- **新的同步视频协议**：实现 [VideoInference](embodiedcaption/inference.go)，在网关显式注入。沿用固定连接修订、派发检查点和受控传输。外发契约变化时更新依赖修订。
- **新的标注业务**：参考[动作时序](embodiedcaption/actiontimeline/README.md)，定义自己的参数、提示词和结果校验，复用共享视频任务。
- **其他输入、本地计算或异步上游**：独立实现 `TaskExecutor`。同步操作返回输出；异步操作返回上游任务号，`Poll` 只续查原编号。外发前调用 `BeforeDispatch`；结果未知时不重试提交。

工作节点按 `InputType` 和 `Parameters` 自动读取单条 Episode。对象参数与公开索引同名时自动填充，其他输入可在画布绑定固定值、参数或同条上游输出。注册时校验示例与输入类型一致。需要视频时按共享视频实现声明 `EpisodeVideo`、对象输入和模型依赖，并实现 `EpisodeValidator`。返回值默认保留文本或完整 JSON，`JSONResultField` 指定需要展开的摘要。`EpisodeMapping` 可声明单元素文本、动作分段或确定性本地结果复用。更改计算或映射语义时更新 `Dependency.ConfigRevision`。工作节点随工作流提交直接入队。派发前仍须核对原发起人、输入授权和固定的连接修订。

新增算子加入[发布清单](builtin/README.md)，验证后运行 `make migrate`。工作节点使用契约校验通过的已登记实现。所有成员和有效 API Key 均可直接调用。参见[算子设计](../../../prd/operator-design.md)和[日志规范](../../../prd/backend-logging.md)。
