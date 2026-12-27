# PI-LAS 技术 PRD｜工程目录与请求链

本文区分已实现并本地验证的代码与尚未完成的真实云部署验收。生产路由、runner 和数据服务已经接通；本地替身或单元测试不能证明真实对象存储和 Seed 网关可用。

<a id="reference"></a>

## 参考架构：从入口到持久化

入口只负责配置、GORM、服务、路由和 worker 生命周期。请求方向为 Router → Handler → Service → Store；外部存储和模型网关由服务适配器调用。前端依赖方向为 app → features → adapters/shared UI。不照搬参考项目的会话表、计费、第三方登录和默认管理员。

<a id="layout"></a>

## 1. 模块边界

- `api/router` 分离控制台 `/internal` 和客户 `/v1`；Handler 不查数据库。
- `api/service/dataset` 管理目录、完整快照、32 MiB 数据包和输出引用；`api/kodo` 存储适配包管理对象和临时授权。
- `api/service/operator` 管理声明、固定版本、独立测试门槛和公开投影。
- `api/service/workflow` 管理草稿、线性图校验和不可变版本。
- `api/service/execution` 管理正式运行、步骤、租约、恢复和写回。
- `frontend/src/features` 按业务持有状态；适配器集中 URL 与协议转换。

接口由消费方定义。参考 qiniu-aicanvas 的角色分组、具名服务及前端通过适配器读写状态；保留 PI-LAS 在入口显式装配的做法，不把数据库传进 Router，也不引入全局前端状态或跨业务的通用仓储。

- **模型连接归算子业务。** `api/service/operator/modelconnection` 定义服务端连接、脱敏设置和共享 HTTPS 规则；`api/admin` 核验管理员身份并映射 HTTP 协议，`api/store` 加密保存连接，`api/service/operator/embodiedcaption` 负责模型 ID、请求和结果校验。采用按业务组织和显式装配，不增加供应商注册或通用模型客户端。验收覆盖设置保存、连接轮换和公网目标限制。
- **算子调用。** 采用参考工程的声明与实现配对，由 PI-LAS 入口显式装配精确版本。算子负责拆分输入、计算、业务校验与产物格式；目录负责版本与启用门槛；工作流负责图；执行服务负责授权、调度、派发检查点、回读与发布；数据集服务执行读写。只有声明使用共享模型连接的算子获得受控派发能力；本地 Hello World 只扫描固定录制索引并追加报告。
- **结构与验收。** 验证记录以工作台和精确算子版本为键；仅共享模型连接类保存并复核连接修订。本地算子不引用模型连接表。节点独立记录开始处理与外发标记，恢复只复用已核验产物。用真实 PostgreSQL 验证无 Key 测试及工作流、换 Key 的隔离、权限和外发边界。
- **数据库初始化。** `api/model/entity` 声明当前表，所有共享资源使用 `workspace_id`。客户令牌专表只保存范围、名称、摘要和签发时间；存储分别持久化 `s3_endpoint` 和 `download_domain`。`api/migration` 依据实体检查当前 schema。显式初始化在事务锁下创建整套表；已有 PI-LAS 表时只检查，不做结构补齐、改名或数据转换。网关启动只读检查。真实路由和数据库回归在 `api/cmd/server`；初始化、冲突回滚、重复与并发验证在 `api/migration`。
- **跨业务服务。** 数据集和运行 Handler 只依赖各自请求用到的服务方法。构造函数仍返回具体类型，仓储和事务边界保持原样。
- **录制表单。** `frontend/src/features/datasets` 的登记、首次绑定和换绑共用录制目录状态：切换来源或路径时丢弃已选目录和预检结果；只有已确认的目录与当前预检可以生成提交字段。状态 Hook 消费具名目录读取接口，HTTP 仍在适配器；目录组件通过数据与回调复用，结果目标使用独立流程。用浏览器回归核对路径变更、分页、重试和写入行为。

新增同类算子时，在 `api/service/operator/<name>` 实现 `Definition` 和 `ExecuteOperator`，负责输入拆分、模型请求和结果校验；在 `api/cmd/server` 的 `operator.NewCatalog` 调用中加入实现。参数使用测试弹窗和画布支持的字符串、数字、布尔、标量枚举或提示词控件时，无需修改页面。复杂参数需要扩展共享渲染器；本地计算或其他数据端口需要先定义相应的验证与产物契约。算子产物的结构或含义发生变化时注册新版本，已保存的工作流继续使用原版本。

## 2. 已实现路由

控制台路由：

- `GET /internal/datasets/{dataset_id}/preview?page=1`：返回当前录制的 Episode 页，每页至多 20 条以及校验得到的总数；超出末页时返回末页。已发布结果使用固定快照。
- `GET /internal/datasets/{dataset_id}/preview/video?episode=0&camera_key=…&input_revision=…`：只供共享控制台读取选中机位的 MP4，不缓存或下发存储签名。服务重新解析当前目录或读取固定快照，校验读授权与 Episode 修订，以半开时间窗切片，再复核引用对象。原分片限 128 MiB，派生视频限 120 秒和 12 MiB，超限提示且不截断。
- `PATCH /internal/datasets/{dataset_id}`：更新登记名称和可选显示名称；普通录制也可提交原位置、新位置及新目录的预检修订，一次更新目录与 Episode 数。返回同一数据集 ID。
- `DELETE /internal/datasets/{dataset_id}`：移除无引用登记，返回数据集 ID。
- `POST /internal/admin/operators/{operator_id}/versions/{operator_version}/runs`
- `GET /internal/admin/operators/{operator_id}/versions/{operator_version}/runs/{run_id}`
- `POST /internal/workflows/{workflow_id}/runs`
- `GET /internal/workflows/{workflow_id}/runs`
- `GET /internal/workflows/{workflow_id}/runs/{run_id}`
- `GET /internal/admin/model-connection` 与 `PUT /internal/admin/model-connection`：读取脱敏连接和保存新配置。

客户路由：

- `POST /v1/operators/{operator_id}/versions/{operator_version}/runs`
- `POST /v1/workflows/{workflow_id}/runs`
- `GET /v1/runs/{run_id}`

`api/router/public.go`、`api/router/console.go` 和 `prd/openapi.json` 已按这些路径对齐。客户与控制台身份、可见范围和回执读取规则独立，不把内部接口当作客户别名。

数据集写入复用现有控制台认证、共享范围和幂等回执：`api/handler/dataset_settings.go` 接收登记字段，`api/service/dataset/settings.go` 校验元数据，`api/store/dataset_settings.go` 按范围和 ID 写入；删除由范围复合外键保护快照和运行引用。列表沿用工作流的编辑及删除确认交互。验收覆盖重放、同名冲突、跨范围、引用保护及存储不可读。本地录制仅在显式测试装配中接入，采用具名构造和依赖注入，不照搬参考工程的统一 Handler 或 Gin，生产启动保持只读检查。

录制浏览沿用同源登录、数据集服务与存储适配器，无新表或外部回调。`api/service/dataset` 与具身语义标注复用同一个切片实现：Go 直接启动本机 `ffmpeg` 命令，使用 `libx264` 编码，关闭外部媒体引用，并限制并行预览数。`frontend/src/features/datasets` 管理页和当前机位，适配器请求片段，浏览器在内存中播放并在切换时释放。验收覆盖超过一页、共享分片的相邻 Episode 不串片、权限撤销及修订变化、切换机位与重试。

### 录制接入与结果保存

授权根决定可读或可写的范围；录制登记引用当前目录，可以换绑；输入快照固定当次位置与对象修订。算子消费快照对应的完整数据包。运行尝试在授权结果区内拥有独立目录，最终结果发布后才成为可读的数据集。

- **下载配置。** 管理接口和仓储分别传递 `s3_endpoint` 和 `download_domain`，至少填一项。`api/kodo` 对已配置域名按所填 HTTP 或 HTTPS 协议使用七牛原生签名，只有未填写域名时才向官方 HTTPS S3 区域端点发送 SigV4 请求；失败不自动换路或更换协议。列举、查验和上传继续使用七牛 UC 返回的 HTTPS 路由。验收覆盖重复初始化保留已保存配置、两字段回填、按显式协议读取、拒绝错误地址及证书诊断。
- **存储授权。** `frontend/src/features/admin` 与 `api/admin` 复用现有的按根授权，分别展示录制来源和结果保存区。`api/store` 继续以工作区、位置 ID、桶、前缀和操作范围鉴权；`api/kodo` 仍负责对象和签名。控制台登录态与客户服务令牌各自认证，现有运行接口共用启用的工作台录制来源。存储列表不查凭证；仓储按工作台和连接 ID 解密，只有管理员配置弹窗通过不缓存的详情接口读取凭证。更新沿用原连接 ID 和用途、桶、前缀边界。验收覆盖两种身份的读源及停用拒绝、凭证回填与更新、普通成员和服务令牌无法读取配置。同桶源、结果根互不重叠。登记仅在用户显式保存并通过校验时改指新的授权目录；运行恢复只用快照固定的原位置。
- **录制登记。** `frontend/src/features/datasets` 的目录浏览和手填共用选定位置与预检。桶和连接标识来自授权选项；相对目录保留对象键大小写，补末尾斜线，拒绝 URL、绝对路径、反斜线、空路径段和点路径段，不解码对象键。复用 `POST /internal/datasets/directory-check`，由 `api/service/dataset` 核对根下的 `meta/info.json`、任务表和 Episode 索引，按索引校验 Parquet 与 MP4 分片及相机时间段。支持范围以现有视频型 `v3.0` 解析器为准；目录名和分片编号不写死为样例值。预检拒绝嵌套的第二份录制，修订覆盖授权位置及目录下的全部对象；提交时复核授权和预检修订。首期不增加文件上传接口或本地文件读取路径。
- **录制换绑。** 列表编辑沿用目录选择与预检；服务在回执事务外复核对象修订，在事务内锁定读源授权，按原位置条件更新目录、名称和 Episode 数。只允许换绑普通录制。快照仓储同时保存连接、桶和前缀，运行恢复、样本读取和发布授权均使用快照位置。验收覆盖并发换绑、预检失效、名称冲突、禁止换绑发布结果和仍可读取已有快照。
- **结果发布。** `frontend/src/features/workflows` 的控制台运行表单面向结果区。由 `api/service/execution` 和现有仓储在受理及幂等边界内固定授权目标、分配本次所需的预留目录，继续用现有 TARGET、暂存路径和发布事务；内部 TARGET 只供运行使用，不出现在数据集目录和详情里。外部存储 I/O 在事务外进行。每次运行写独立目录，断点恢复只用原位置；结果区不能作为普通源浏览，只有通过校验并已发布的精确目录可按固定快照读取。客户 `/v1` 继续使用现有 `target_dataset_id` 协议，控制台使用 `result_connection_id`，独立测试同样通过 `result_connection_id` 固定隔离目标。
- **容量与验收。** 目录预检读索引和对象元数据；完整运行仍有 32 MiB 整包限制，在超限外发前失败。扩大运行规模时另行评审按对象清单固定修订、分片流式读写及阶段恢复；不能截断录制或直接解除限制。验证用 SDK 生成的多 Episode、多相机录制，覆盖新增和待绑定、合法前缀、越界、缺分片、换目录后不能沿用旧预检修订、提交前对象变更或源停用、超限仍可登记但不能执行、重复提交不重复分配目标、失败不发布、发布后合规复用，以及同桶源和结果重叠拒绝。七牛真实环境另验列举、预览和写回。

LeRobot 解析位于 `api/service/dataset`，仅依赖可按修订读取的对象。目录授权由调用方负责，运行和模型证据复用已获准的内存数据，不创建目录服务。运行阶段回读先根据固定 TARGET 和尝试标识重建目录，再核对清单、对象修订和 Episode。进入完成事务后只复核授权并写入数据集及快照，仓储不从检查点补写快照位置。

<a id="operator-catalog"></a>

### 算子目录和门槛

`api/service/operator` 给出固定端口、参数和版本。模型连接记录按共享工作空间保存；独立密钥文件 `model-connection.key` 随配置状态目录备份。地址与密钥由管理员维护，密钥加密；同地址留空保留密钥，换地址须提供新 Key。更新修订立即撤销依赖该连接的版本的启用状态。目录不向成员返回模型连接。

<a id="run"></a>

## 3. 正式数据集运行

版本图必须是一个数据集源、至少一个算子的线性链。运行固定完整输入快照、版本和 TARGET，完整包上限 32 MiB。运行先持久化后返回 202；worker 保存节点步骤、租约、请求标识与写回检查点。恢复只复用已经持久化完成的阶段；调用结果未知时不会自动重发，当前没有原服务查单协议。已发布结果再次用作输入时，按该数据集的固定输出快照重新核对结果对象修订；任一对象被修改时拒绝运行。

前端位于 `frontend/src/adapters/workflows/runs.ts`、`use-workflow-run.ts`、`workflow-run.tsx` 和运行历史组件。Go 路由、runner、具身标注执行器 和数据服务已接通，并通过相关 Go 与路由本地测试。

<a id="formal-model"></a>

### 具身语义标注

`las_embodied_caption@v1` 在 `api/service/operator/embodiedcaption` 执行，以 `doubao-seed-2-1-pro-260628` 调用用户配置的 OpenAI 兼容 `POST /chat/completions`。按 [Modelink Chat Completions](https://docs.modelink.ai/api/chat-openai#createChatCompletion)，参考 [robot-annotation-eval](https://github.com/luoliwoshang/robot-annotation-eval) 的视频消息和动作切点规则，以 Bearer 鉴权，每条请求包含一个 `video_url` 视频 data URL、`fps` 与文字任务；通过所配置的兼容网关直接请求模型。参考项目 Modelink 预设的 ID 为 `bytedance/doubao-seed-2-1-pro`；当前版本发送上面明确指定的 ID，要求所配置的接口支持该 ID。生产地址为公网 HTTPS 443，逐次校验 DNS 结果并对连接固定校验后的目标 IP，禁止重定向和代理。

- 端口是一进一出的 LeRobot V3。节点支持 `camera_key`、`query`、`fps`（默认 4，范围 1–10）。未指定相机时优先使用头部、正面或唯一相机；无法确定时需指定。输入快照与每步的完整包限 32 MiB，片段限 120 秒与 12 MiB。FFmpeg 只在快照时间窗内切片，重新编码无音轨 MP4。无 Episode 无法运行此算子。
- 派发前复核账户、读源、写目标及连接修订；执行器不发送整个分片或轨迹。步骤先保存派发标记，进程恢复时若暂存阶段还未确定完成，标记 `MODEL_RESULT_UNKNOWN`，禁止自动重发。恢复粒度是步骤；不提供模型查单或逐 Episode 断点续跑。
- 模型返回 `task_description` 和 `segments[{start,end,skill,object?,description}]`。动作以片段开头为 0 秒，连续动作共用切点，等待和不可见时段保留空档；允许静止视频没有动作，但模型声明未收到视频时拒绝写回。时段必须有序、互不重叠且在时长内。全部成功后在原始数据包追加 `pilas/annotations/embodied-caption-000001.v1.json`，文件包含模型与输入快照及逐 Episode 的索引、修订和相机。重复节点顺序追加新的标注清单。产物回读核验后，最终节点才发布共享数据集与快照。

<a id="operator-test"></a>

## 4. 管理员独立算子测试

版本详情的「测试算子」提交 `dataset_id`、`result_connection_id`、`confirm_external` 和可选的 `parameters`，使用 Idempotency-Key。测试固定完整输入和版本所需的执行依赖，以正式调用路径处理整个数据集，只回读隔离结果并保存原 TEST 回执。在同一完成事务中以精确算子版本和该版本实际依赖为条件启用；轮换期间的旧测试不能启用新连接。

独立测试回执携带按运行排序的阶段事件。事件按工作台和运行隔离，只向发起测试的管理员返回阶段、时间及可用的 Episode 索引和 HTTP 状态；不保存凭证、样本或模型正文。事件随现有回执返回，终态事件和回执同事务提交。结果区回读失败区分证书、DNS、超时和 HTTP 拒绝，不输出私有地址。当前没有独立日志端点或自动清理。扩展计划见 [算子与测试日志设计稿](operator-design.md)。

## 5. 数据端口、快照与暂存

源与结果分别授权；数据集快照包含目录对象修订和 Episode 清单。隔离测试和工作流中间结果不出现在共享数据集目录，正式输出按原 TARGET 发布。

当前结构由 `api/migration/schema.go` 注册 14 张表：

| 业务 | 持久化边界 |
| --- | --- |
| 账号和访问 | 用户、一次性邀请、客户服务令牌。邀请可先于账号存在；令牌以独立调用方和撤销状态保存。 |
| 平台配置和算子 | 存储授权、模型连接、算子验证。存储与模型的密钥和授权范围各自独立；无需模型连接的算子也能保存版本验证。 |
| 工作流 | 工作流保存可变草稿，版本保存运行引用的不可变图。 |
| 数据集 | 登记保存当前位置，快照固定一次运行的输入或输出。可换绑录制不改变已有快照。 |
| 执行 | 运行保存租约和整体结果，步骤保存各自的派发与写回检查点。独立测试、客户算子执行和工作流共用运行和步骤两表。独立测试另存有序诊断事件。 |
| 请求回执 | 回执跨写操作按调用方和幂等键保存，和业务写入同事务提交，可以独立过期。 |

录制加工和结果发布统一使用正式运行；启动只装配运行执行器。验收核对空库表集合、录制目录换绑、运行恢复、写回和引用保护。初始化仅创建注册实体对应的表。

<a id="formal-runs"></a>

## 6. 验证状态与开放边界

路由、runner、数据服务、32 MiB 限制、快照和原子回执已实现并通过本地 Go 与路由测试。提交前仍须运行仓库统一检查和需要 PostgreSQL 的集成测试。当前没有完成真实对象存储和 Seed 网关的部署验收，因此只能报告“代码已实现、本地已验证”，不能报告“真实云生产已验证”。
