# 算子架构

根包定义 `TaskDefinition`（公开契约）、`TaskExecutor`（输入校验与单次执行）和 `TaskCatalog`（联合工作台登记读取目录）。[任务服务](../operatortask)负责授权、资格、幂等、租约和恢复；算子实现不读写任务表。

| 目录                                                             | 职责                                     |
| ---------------------------------------------------------------- | ---------------------------------------- |
| [builtin](builtin/README.md)                                     | 发布清单，供迁移读取声明、网关装配实现   |
| [helloworld](helloworld/README.md)                               | 不依赖模型的本地问候算子                 |
| [embodiedcaption](embodiedcaption/README.md)                     | 视频输入、媒体检查、提示词约束和结果校验 |
| [actiontimeline](embodiedcaption/actiontimeline/README.md)       | 动作时序标注                             |
| [objectrecognition](embodiedcaption/objectrecognition/README.md) | 交互物品识别                             |
| [soptimeline](embodiedcaption/soptimeline/README.md)             | 候选 SOP 时序标注                        |
| [chatcompletions](embodiedcaption/chatcompletions/README.md)     | 当前视频模型协议                         |
| [modelconnection](modelconnection/README.md)                     | 模型连接与受控 HTTPS 传输                |

[网关](../../cmd/internal/gateway/gateway.go)选择推理实现和媒体解析器，再通过 `builtin` 绑定发布声明。视频场景和模型适配器都依赖 `embodiedcaption`，彼此不引用；[迁移](../../migration/migration.go)只登记同一清单里的 ID。

## 扩展方式

- **同协议的新模型**：用请求的 `model_name` 指定已配置连接支持的模型，按现有资格流程验证。默认模型只填充界面示例。
- **新的同步视频协议**：实现 [VideoInference](embodiedcaption/inference.go)，在网关显式注入。沿用固定连接修订、派发检查点和受控传输。外发契约变化时更新依赖修订并重新验证。
- **新的标注业务**：参考[动作时序](embodiedcaption/actiontimeline/README.md)，定义自己的参数、提示词和结果校验，复用共享视频任务。
- **其他输入、本地计算或异步上游**：独立实现 `TaskExecutor`。同步操作返回输出；异步操作返回上游任务号，`Poll` 只续查原编号。外发前调用 `BeforeDispatch`；结果未知时不重试提交。

新增算子加入[发布清单](builtin/README.md)，验证后运行 `make migrate`。算子登记后可浏览，执行仍需资格。参见[算子设计](../../../prd/operator-design.md)和[日志规范](../../../prd/backend-logging.md)。
