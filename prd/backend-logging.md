# 后端日志与排障

Go 网关、迁移和算子任务通过 `api/logging` 的 `slog` 写标准错误流，每行一条 UTC JSON。部署环境管理访问、轮转和保留；任务状态与恢复以持久化回执和检查点为准。

## 按编号定位

| 标识           | 排查方法                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------ |
| `request_id`   | 从 `X-Request-ID` 或错误正文查 `http.request`；进入路由前的故障查 `http.server_diagnostic` |
| `migration_id` | 关联迁移开始、失败与完成；`migration.step_applied`、`migration.operator_registered` 和 `migration.schema_ready` 在事务提交后记录，`step` 标识本次实际执行的增量步骤      |
| `import_id`    | 关联 `pi-las test_data` 的成员验证、预检、上传、登记和结算。仅在回执与远端修订一致后记录 `test_data.uploaded`，在已提交或复用时记录 `test_data.dataset_ready`、`test_data.workflow_ready` 和对应资源编号，不记录邮箱、口令、桶路径或签名 |
| `task_id`      | 关联受理、重放、查询和后台事件；后台还携带原受理 `request_id` 和 `operator_id`             |
| `run_id`       | 关联工作流领取、步骤入队和最终结算；步骤事件通过 `task_id` 接到子算子日志                    |

HTTP 每请求结算一次，记录方法、路由模板（未匹配为 `unmatched`）、状态、耗时、响应字节和结果。算子回执 Poll（控制台、客户 API）、任务中心列表、工作流目录和工作流回执详情的成功查询降为 DEBUG，默认不输出；失败、拒绝和取消仍按原级别记录。认证成功才记录 `actor_id`、`workspace_id`、`auth_kind`；取消且未写响应时 `status=0`。启动与迁移记录连接、校验、监听、就绪和关停结果；清理失败另记，保留主错误。

依赖错误用 `logging.Diagnose` 附安全组件、操作和原因，缺失时用 `DiagnoseIfMissing` 补足；通过 `ErrorAttrs` 输出。区分 SQLSTATE、DNS、TLS、超时、连接拒绝、上游状态和协议错误；没有响应时省略上游状态。七牛按区域发现、列举、元信息、下载选路和修订核验区分操作；FFmpeg 记录阶段与退出码。

INFO 记正常结算和已提交的检查点，WARN 记预期拒绝、暂时查询失败与取消，ERROR 记服务端、后台和结算失败。同一错误避免重复记录，结算失败单独记。

部署时的工作台初始化通过 `migration_id` 关联。登录通过 `request_id` 关联请求结算，拒绝请求不记录未经验证的身份。添加用户、本人改密和管理员重设成员密码复用请求结算，通过路由模板和已认证操作人区分。密码、邮箱和原点均不进入日志。

## 算子事件

| 事件                                                                    | 能确认什么                                                                             |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `operator.submit_receipt`                                                | 已提交的受理或幂等回执                                                                |
| `operator.claimed` / `operator.dispatch_recorded`                       | 领取已提交，读 `dispatched` 和 `resume_upstream` 判断接管路径 / 派发标记已提交，可出站 |
| `operator.execution_started` / `operator.upstream_request_started`      | 开始调用算子实现 / 派发标记提交后开始发起模型 HTTP 请求，附脱敏请求结构                  |
| `operator.upstream_response` / `operator.upstream_body_received`         | 已收到 HTTP 响应头 / 已读完限长的成功 HTTP 正文；记录耗时，正文只记字节数               |
| `operator.poll_scheduled` / `operator.poll_retry`                       | 已保存原上游编号与下次查询时间 / 查询暂时失败，可重查原编号                            |
| `operator.completed` / `operator.failed` / `operator.settlement_failed` | 成功终态已提交 / 失败终态已提交 / 无法确认终态落库                                     |

已知上游编号后，例行续查的领取和重新排期只记 DEBUG；首次保存上游编号、续查失败和结算仍记录。

模型出站日志记录方法、固定协议端点、请求字节数、请求头类型和正文实际包含的字段名；Authorization 固定为脱敏标记。该事件能确认网关开始发起调用，不能证明上游已收到请求。模型明确拒绝时，可用 `upstream_status` 和 `upstream_rejected` 定位。上游返回 HTTP 401 且机器码明确表示 API Key 已禁用时，记录 `upstream_api_key_disabled`。未收到响应头即超时记 `response_header_timeout`；已读到响应头但正文超时记 `response_body_timeout`。收到完整正文后仍可能因截断标记、空回复或校验失败而无标注可用。任务结算事件记录本次尝试耗时，成功时还记录已保存结果的字节数。日志不写模型正文，已验证的业务输出由原任务回执读取。遇到 `MODEL_RESULT_UNKNOWN` 先核对持久化检查点，不因日志断档补发。

具身标注质检复用模型推理日志，核对派发标记早于请求。模型回复缺少片段或证据时查 `invalid_audit`，判定 REJECT 仍是成功回执。不得记录标注、模型原文和证据。

LAS 复用上述事件。按平台任务号与原请求编号关联，`component=las` 和 `operation=submit` 或 `poll` 区分阶段，记录耗时、字节数和 HTTP 状态。凭证读取失败查 `las.settings_credentials_unreadable`。鉴权和参数拒绝分别查 `authorization_rejected` 与 `parameter_rejected`。临时故障查 `upstream_unavailable`，只有原编号的查询可以重新排期。上游自由文本、样本和产物链接不进入日志。

## 工作流事件

运行输入预检遇到无法读取的存储凭证时，HTTP 结算返回 `STORAGE_UNAVAILABLE`，记录 `load_credentials`、`credentials_unreadable` 和连接编号；此时还没有受理运行。管理员读取该连接的编辑配置时，`kodo.settings_credentials_unreadable` 用请求编号关联同一故障，表单仍可提交完整的新凭证。

共享池启动时记录 `task_queue.started` 和实际 `concurrency`，所有 worker 退出后记录 `task_queue.stopped`。数据库领取失败记录 `task_queue.claim_failed`、故障诊断和进程内 `worker` 编号；该编号也随每次领取和执行事件输出。空队列不输出日志。

`workflow.claimed` 在 DEBUG 记录已提交的编排租约。`workflow.step_queued` 和 `workflow.step_completed` 都在对应步骤提交后记录；`workflow.node_reused` 在命中提交后记录节点、Episode 与来源运行编号。`workflow.completed` 和 `workflow.failed` 只记录已提交的终态。受理和结算均可按范围和目标节点关联，成功结算统计各节点计算与复用的 Episode 数量。不记录字段值和缓存指纹。推进未落库时记录 `workflow.advance_incomplete`，尚未提交的状态由原租约到期后接管。

发布前复核录制遇到存储不可用时，记录一次 `workflow.publication_read_retry`、运行编号和脱敏原因，只重读原输入。

视频任务先记录 `workflow.clip_requested`。解码名额已满时按原任务号记录 `workflow.clip_waiting`，等待失败在结算日志中标明 `wait_video_slot` 和取消或超时原因。此时还未向模型派发。

工作流保存和删除提交后分别记录 `workflow.saved` 和 `workflow.deleted`，可用请求编号、操作人编号和工作流编号关联 HTTP 回执。拒绝或数据库写入失败时只记录请求结算及安全诊断，不记录写入成功。

测试文件上传复用同源请求结算。按请求编号查询 `POST /internal/operators/test-media`，七牛拒绝时核对 `operation=upload_test_media`、`connection_id`、原因和上游状态。上传未确认时不自动重传，文件名、文件内容、临时链接和签名不记入日志。

数据集删除在事务提交或成功重放后记录 `dataset.delete_receipt`，用 `dataset_id` 和 `request_id` 关联 HTTP 结算。失败时由请求日志记录安全原因。

任务中心隐藏、撤销在幂等事务提交或重放后记录 task_center.hide_receipt、task_center.restore_receipt。按请求编号关联 HTTP 结算，失败只记录安全操作与故障分类，禁止输出搜索词和任务内容。

## 发布训练事件

通过 request_id 关联请求。training.plan_receipt、training.key_receipt、training.delete_receipt 只在事务提交或成功重放后记录 plan_id。training.read_verified 表示本次内容已准备好，核对 HTTP 状态和字节数判断传输情况。training.read_failed 按发布号和安全错误分类排查。未授权请求查看 HTTP 结算，采集与训练机共用 client_token 身份。capture.key_receipt 在换绑提交或回执重放后关联 recording_id。密钥签发、回看与补存只用 HTTP 结算的 request_id、已认证 actor_id、路由模板和结果排障。禁止记录令牌、摘要、样本、对象路径、脚本或显示名。

## 脱敏

只记录枚举、数值、固定安全文案及可信编号。禁止记录凭证、Cookie、配置、私有地址、签名链接、桶与对象路径、DSN、SQL 及参数、幂等键、租约、业务输入输出、提示词、媒体、上游任务号和第三方错误正文。原始错误或 panic 值不输出，可记录安全代码位置。

## 交付前检查

1. 用响应头、错误正文和日志核对请求编号，确保拒绝不附未经认证的身份；用任务号关联受理、重放、查询和后台检查点。
2. 模拟依赖失败，检查安全操作和原因；用 `make test-db` 验证提交、回滚、接管、续查原编号、未知不重发，以及结算失败不记成功。
3. 注入假凭证、签名 URL、私有地址和业务载荷检查脱敏；交付时注明运行过的验证和真实云端未验项。

校对副本在回执提交后按数据集编号关联。结果交付使用 dataset_id、阶段和已核验的文件数关联，拒绝、重入和成功分开记录。禁止记录标注正文、源对象键、上传签名或云端响应正文。
