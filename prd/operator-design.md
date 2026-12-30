# 独立算子设计

开发流程见[新增算子与组合工作节点](../api/service/worknode/README.md)。

> 工作流接入见[算子契约、字段绑定与工作节点适配器](operator-workflow-design.md)及[验收方案](operator-workflow-acceptance.md)。每个算子在自己的业务包声明工作流能力。独立调用沿用本文协议。

算子是一项可独立调用的业务能力。算子目录列出工作台已登记且有代码实现的算子，并按 ID 提供详情。算子广场、API 接入和在线测试都使用同一份定义。

## 定义与执行

- `operator_id` 唯一定位算子。代码声明名称、分类、参数、输入和输出示例，业务实现校验输入和结果。
- 控制台详情按 `TaskDefinition` 返回卡片信息、参数、演示、外发说明和展示方式。默认示例和 `test_examples` 各项均包含 `example_input` 与 `example_output`。切换模板时成对使用，示例不会写入真实任务回执。连接修订、内部映射和执行依赖仅供服务端使用。
- 输入与输出可为任意 JSON 值，各限 512 KiB。输入必须符合声明的 JSON 顶层类型。省略 `data` 会被拒绝，显式 `null` 只适用于声明 `null` 的算子。平台校验格式、体积和输入类型，再交给算子校验业务字段。
- 将实现加入代码发布清单，再运行 `make migrate` 按工作空间登记 ID。网关启动只读核对登记。登记后所有成员和有效 API Key 可直接调用，工作节点使用相同的发布契约。
- 算子实现的 Submit 可直接返回结果或返回上游任务号，此时用实现的 Poll 续查。调用方身份、回执范围和任务恢复由独立任务服务管理。

## Submit / Poll

两种操作都使用 POST、`application/json`，并必填 `operator_id`。

| 操作   | 其他必填项                        | 成功响应                                     |
| ------ | --------------------------------- | -------------------------------------------- |
| Submit | `data`、HTTP 头 `Idempotency-Key` | `202` + `metadata`                           |
| Poll   | `task_id`                         | `200` + `metadata`；仅 `COMPLETED` 含 `data` |

`metadata` 包含 `task_id`、`task_status`、`business_code`、`error_msg`、`submit_time`，终态另有 `end_time`。状态为 `PENDING`、`RUNNING`、`COMPLETED`、`FAILED`、`TIMEOUT`；成功码为字符串 `"0"`。受理或查询错误使用 HTTP 错误；已受理任务的失败记录在回执中。

Submit 在同一事务保存任务和幂等回执。24 小时内，同工作空间、发起人及用途下，同键同参返回原受理回执，同键异参返回 `409`。Poll 在同一工作空间、发起人、用途和算子 ID 下只读已保存的回执。

## 调用与恢复

- 控制台使用登录态，客户使用 Bearer 服务令牌。在线测试即普通运行，存在外发时由发起成员逐次确认。回执仅原发起人按用途读取。新任务绑定当前连接，在途任务不能切换修订。
- 后台可接管本地任务。外发前复核身份和依赖并保存派发标记；有上游编号时只查询原任务。结果不明且没有可续查的编号时，以 `MODEL_RESULT_UNKNOWN` 结束，平台不自动重发。

新增算子与模型协议的实现位置见[算子源码说明](../api/service/operator/README.md)。工程细节见[技术 PRD](technical-prd.md)，调用方法见[客户 API](developer.md)。
