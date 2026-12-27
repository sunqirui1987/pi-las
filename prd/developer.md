# PI-LAS 客户 API 接入指南

只有所选算子或工作流版本含外发节点时才需要提交 `confirm_external: true`。本地 `hello_world@v1` 可以省略该字段。

客户用一个通用 Bearer API Key 运行固定算子版本和真实工作流，并通过统一回执查询状态。路由、runner、数据服务与 OpenAPI 已实现并通过本地测试；真实云部署尚未验收。

## 1. 认证与幂等

管理员签发一个通用 API Key，客户端发送 `Authorization: Bearer <key>`。产品不要求客户选择动作权限。写请求还需 `Idempotency-Key`；24 小时内同键同参返回原结果，同键异参返回 409。业务写入与成功回执使用同一事务边界。

## 2. 运行算子

`POST /v1/operators/{operator_id}/versions/{operator_version}/runs`

```json
{
  "dataset_id": "ds_input",
  "target_dataset_id": "ds_target",
  "confirm_external": true
}
```

只有独立测试已成功启用的精确算子版本可以受理正式运行。旧版本测试不会启用当前版本。完整数据包上限为 32 MiB。

## 3. 运行工作流

`POST /v1/workflows/{workflow_id}/runs`

```json
{
  "workflow_version": 1,
  "dataset_id": "ds_input",
  "target_dataset_id": "ds_target",
  "confirm_external": true
}
```

工作流必须是一个源节点后接至少一个已启用算子的线性链。提交固定完整输入快照和 TARGET，先持久化再返回 202。

## 4. 查询运行

`GET /v1/runs/{run_id}`

回执状态为 QUEUED、RUNNING、SUCCEEDED 或 FAILED，并可包含输入快照、节点步骤、输出数据集和安全错误。状态未知时查询原 run_id，不创建新运行。

## 5. 数据与当前限制

- 普通独立测试的 TARGET 产物只是测试暂存，不发布共享数据集；正式运行成功才返回正式输出数据集与快照。
- 客户不能获得存储或外部算子凭证。
- 路由、OpenAPI、runner、快照与回执事务已本地验证；真实存储和外部算子部署尚未验收。
- 完整请求和响应定义以 [客户 OpenAPI](openapi.json) 为准。

## 6. 错误处理

客户端应区分认证失败、资源不可见、版本 UNAVAILABLE、幂等冲突、包超限、无获准路由和执行失败。只有服务端明确返回可重试且幂等语义可确认时才重试。
