# 后端日志与排障

Go 网关、迁移和算子任务通过 `api/logging` 的 `slog` 写标准错误流，每行一条 UTC JSON。部署环境管理访问、轮转和保留；任务状态与恢复以持久化回执和检查点为准。

## 按编号定位

| 标识           | 排查方法                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------ |
| `request_id`   | 从 `X-Request-ID` 或错误正文查 `http.request`；进入路由前的故障查 `http.server_diagnostic` |
| `migration_id` | 关联迁移开始、失败与完成；`migration.operator_registered` 和 `migration.schema_ready` 在事务提交后记录      |
| `task_id`      | 关联受理、重放、查询和后台事件；后台还携带原受理 `request_id` 和 `operator_id`             |

HTTP 每请求结算一次，记录方法、路由模板（未匹配为 `unmatched`）、状态、耗时、响应字节和结果。认证成功才记录 `actor_id`、`workspace_id`、`auth_kind`；取消且未写响应时 `status=0`。启动与迁移记录连接、校验、监听、就绪和关停结果；清理失败另记，保留主错误。

依赖错误用 `logging.Diagnose` 附安全组件、操作和原因，缺失时用 `DiagnoseIfMissing` 补足；通过 `ErrorAttrs` 输出。区分 SQLSTATE、DNS、TLS、超时、连接拒绝、上游状态和协议错误；没有响应时省略上游状态。七牛按区域发现、列举、元信息、下载选路和修订核验区分操作；FFmpeg 记录阶段与退出码。

INFO 记正常结算和已提交的检查点，WARN 记预期拒绝、暂时查询失败与取消，ERROR 记服务端、后台和结算失败。同一错误避免重复记录，结算失败单独记。

## 算子事件

| 事件                                                                    | 能确认什么                                                                             |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `operator.submit_receipt` / `operator.poll_receipt`                     | 已提交的受理或幂等回执 / 获准读取的状态                                                |
| `operator.claimed` / `operator.dispatch_recorded`                       | 领取已提交，读 `dispatched` 和 `resume_upstream` 判断接管路径 / 派发标记已提交，可出站 |
| `operator.upstream_response`                                            | 已收到 HTTP 响应，仍须校验协议和业务结果                                               |
| `operator.poll_scheduled` / `operator.poll_retry`                       | 已保存原上游编号与下次查询时间 / 查询暂时失败，可重查原编号                            |
| `operator.completed` / `operator.failed` / `operator.settlement_failed` | 成功终态已提交 / 失败终态已提交 / 无法确认终态落库                                     |

模型明确拒绝时，可用 `upstream_status` 和 `upstream_rejected` 定位；日志和任务回执不保存模型服务的错误正文。遇到 `MODEL_RESULT_UNKNOWN` 先核对持久化检查点，不因日志断档补发。

## 脱敏

只记录枚举、数值、固定安全文案及可信编号。禁止记录凭证、Cookie、配置、私有地址、签名链接、桶与对象路径、DSN、SQL 及参数、幂等键、租约、业务输入输出、提示词、媒体、上游任务号和第三方错误正文。原始错误或 panic 值不输出，可记录安全代码位置。

## 交付前检查

1. 用响应头、错误正文和日志核对请求编号，确保拒绝不附未经认证的身份；用任务号关联受理、重放、查询和后台检查点。
2. 模拟依赖失败，检查安全操作和原因；用隔离 PostgreSQL 验证提交、回滚、接管、续查原编号、未知不重发，以及结算失败不记成功。
3. 注入假凭证、签名 URL、私有地址和业务载荷检查脱敏；交付时注明运行过的验证和真实云端未验项。
