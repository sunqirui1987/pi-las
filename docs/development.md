# PI-LAS 开发指南

[返回首页](../README.md) · [English](development.en.md) · [使用指南](guide.md)

## 本地开发

准备 [Go 1.25](../go.mod)、Node.js 24（与 CI 一致）、npm、Make 和 Docker Compose。录制预览及相关测试还需要带 `libx264` 的 FFmpeg。

本地 Make、Docker 和 CI 的构建依赖使用[国内镜像](../prd/technical-prd.md#部署目录与构建依赖)。Make 在当前进程中设置 Go 模块代理，前端读取 `frontend/.npmrc`。单独运行 Go 命令时，可在当前终端设置同一组代理。

```sh
export GOPROXY='https://goproxy.cn|https://mirrors.aliyun.com/goproxy'
export GOSUMDB='sum.golang.org https://goproxy.cn/sumdb/sum.golang.org'
```

首次开发请安装 uv，在仓库根目录按 [.env.example](../.env.example) 填写 `.env`。未创建文件时，第一次执行 `make env` 会生成一份仅本人可读写的模板，填写后再执行。已有文件无需重新复制。

```sh
make env
make run
```

`make env` 从 `.env` 生成私有的 `configs/config.yaml`、`configs/postgres.yaml`，保留 ROS 2 和任务队列配置。开发库端口已在监听时直接使用，本机端口拒绝连接时才执行 `make pg`。它接着调用 `make migrate`，首次建号，缺少 Next.js 时安装前端依赖，最后验证管理员并同步平台连接。已有账号不会被重置。如果管理员在工作台改过密码，请同步更新本地 `ADMIN_PASSWORD`。更改数据库名或密码不会重命名已有库或重置数据卷。

`make run` 保持前台运行。仅更改平台连接时，重新执行 `make env` 即可。数据库、监听地址或 ROS 2 配置变化时需重启网关。

打开 [开发控制台](http://127.0.0.1:3000/login)，也可以使用同端口的 [localhost](http://localhost:3000/login)。登录 JWT 按标签页保存，刷新后可继续使用，切换地址需重新登录。`make run` 只读核对必需表和算子登记，额外表不阻塞启动。

从旧版升级时，先运行 `make migrate` 再重启网关并重新登录。工作台使用 12 小时登录 JWT，程序通过「通用 → API Keys」获取 90 天的程序 JWT。原 API Key 已停用，请更新 `PILAS_API_KEY`，重新关联录制和训练版本，并安装 [SDK 0.6.0](../sdk/python/README.md)。

升级已有工作台时，在原库执行 `make migrate`。命令按[已声明的迁移步骤](../api/migration/incremental.go)保留业务数据、归档已知废弃表并登记新算子。升级会解除单管理员索引限制，原邀请表和算子验证表分别改名为同一 schema 内的 `archive_pilas_invitations` 和 `archive_pilas_operator_verifications`。旧邀请链接失效，请在「平台管理」中直接添加用户并选择平台角色。未识别的额外表保持原样。归档名冲突或缺少未声明可补建的表时，迁移回滚，请核对报错和备份，勿清库重试。

算子、工作流和子算子共用 PostgreSQL 队列。开发配置默认每个网关启动 8 个 worker，可将 `task_queue.concurrency` 设为 1 至 64，重启网关后生效。

### 日常命令

| 源码 | 安装版 | 执行范围 |
| --- | --- | --- |
| `make run` | `pi-las start` | 启动工作台。源码版在前台运行，安装版等待容器健康 |
| `make env` | `pi-las env` | 将当前工作台目录的 `.env` 同步到「平台管理」 |
| `make testdata` | `pi-las testdata` | 补齐七牛公开实录，回放并登记双路采集 |
| `make demo` | `pi-las demo` | 核验云端实录和采集登记，执行工作流、发布并训练 |
| `make cleandata` | `pi-las cleandata` | 只清空数据集、工作流、算子任务和训练记录 |

**清空不可撤销。** 在终端核对本机开发库后输入 `cleandata`，直接回车取消。清理范围包括四类数据的派生索引和相关回执。保留账号、会话、API Key、平台连接、密钥、设备和 ROS 2 采集记录以及七牛对象。无需停服，有排队或运行中的相关任务时会中止。可将 [scripts/pi-las](../scripts/pi-las) 链接到 PATH 中作为源码入口。安装版见[部署手册](../deploy/README.md#清理业务数据)。

安装 uv 和 Python 3。安装版需使用带演示工具的 API 镜像，详见[部署手册](../deploy/README.md#命令行管理)。工程检查、建库、迁移和打包目标在 [maintenance.mk](../scripts/maintenance.mk)。

#### 从 .env 同步平台配置

源码读取仓库根的 `.env`，安装版读取实例根的 `.env`。保留安装器写入的项目名和镜像设置。各字段使用单行 `KEY=value`，仅接受字面值。将文件权限设为仅本人可读写，禁止提交。命令不会执行其中的 shell 表达式。

| 平台管理 | 字段 |
| --- | --- |
| 开发库 | `DATABASE_URL`，使用 PostgreSQL URL，密码中的保留字符需做 URL 编码 |
| 网关和控制台 | `LISTEN_ADDRESS`、`CONSOLE_ORIGIN`，使用不同的回环端口 |
| 初始管理员及同步身份 | `ADMIN_EMAIL`、`ADMIN_NAME`、`ADMIN_PASSWORD` |
| 模型 | `MODEL_BASE_URL`、`MODEL_API_KEY`、`MODEL_DEFAULT_MODEL` |
| LAS | `LAS_DEFAULT_API_KEY` |
| 七牛录制 | `QINIU_RECORDING_` 后接 `BUCKET`、`PREFIX`、`S3_ENDPOINT`、`ACCESS_KEY`、`SECRET_KEY`、`DOWNLOAD_DOMAIN` |
| 七牛结果 | `QINIU_RESULT_` 后接相同字段，`DOWNLOAD_DOMAIN` 留空 |

源码不要求工作台已启动。安装版沿用部署数据库与监听配置。两端通过账号服务验证管理员，不创建或替换网页会话。省略全部管理员字段时，同步平台连接会从交互终端读取已有管理员的邮箱和密码。未提供的整组配置不变，默认模型和播放域名可留空。七牛授权按用途、桶和目录匹配，已有授权只更新连接字段。停用、重复或与已启用的其他结果根冲突时停止。保存录制来源时网关向七牛解析区域。各项通过平台管理服务分别保存，失败后已成功的项保留，重跑会跳过相同配置。未提供平台配置时无需登录。

`make testdata` 先核对七牛的 72 个实录对象。需要补传时，优先校验并复用仓库根目录下的 `test_data/`。本地目录校验失败时，移走该目录再重试。没有本地目录时，临时下载约 244 MiB 的官方发布包，下载期间每 10 秒显示已完成的进度。上传中断后重新运行会复用七牛上已核实的对象。

`testdata` 从 `.env` 读取管理员凭证，缺少时在终端提示输入。导入进程验证管理员，脚本另用独立的登录 JWT 完成采集登记，浏览器可以同时登录同一账号。已封存的录制直接复用。需要设备上传时，优先读取与本批采集同名或名为 `testdata` 的 API Key，其次按创建时间从早到晚选择可读取的工作台 Key。已有 Key 保持不变，只有没有可用 Key 时才临时创建并在上传流程结束时撤销。

`demo` 和 `testdata` 各自登录，退出时只撤销本次登录 JWT。若控制台返回 `401 UNAUTHENTICATED`，脚本重新验证原管理员，用原幂等键重试该请求一次。设备 Key 失效、超时或网络中断时不会自动重发。

### 真实链路验收

启动 `make run` 后，确认七牛录制根、唯一启用的结果根、视频模型和 LAS 已配置。准备 Docker 主机网络和本地 `ros:jazzy-ros-core` 镜像，网关配置 `ros2.runtime: docker`。首次先执行 `make testdata`，再执行以下命令。

```sh
make demo
```

1. 默认用 uv 和 Python 3.12 准备[依赖](../scripts/e2e/requirements.txt)，也可用 `E2E_PYTHON=/path/to/python` 指向已安装依赖的环境。使用本机 3000 端口及当前仓库的网关配置。
2. 从七牛回读 8 个样例数据集，检查 32 条完整录制共 11,938 帧及两路采集登记。设备 API 与 ROS 2 DDS 采集和合并优先复用已有回执。缺少采集时回放两段公开短片，保留轨迹，双机位缩小后转 JPEG，不驱动机械臂。
3. 预检 11 条工作流，向配置的视频模型和 LAS 发送短片、任务与上游标注。前五条共用模型配额，每批最多两条，LAS 与追加画布可独立提交。按运行编号核对全部输入和步骤，拒绝复用。逐条回读结果标注，核对节点、算子、示范、字段和输出正文。01–04 逐段对照动作输出与数据集主轨的子任务和起止时间，05–08 的识别、预检或深度结果保留输入轨道，09–11 合并完整录制。单条失败仍核对其他任务，整批通过后才发布训练版本。
4. 发布采集、子任务和全量三个独立版本。通过 SDK 检查子任务开关、π0.7 与灵波输入适配。三个版本都导出为 LeRobot v3.0，按训练、验证分区比对轨迹、轴序、逐帧任务和子任务。按附加列等特征分组，保留原有 `annotation.contact`。每组以 16 帧动作块覆盖所有示范，尾块带掩码。双机位仅在送入模型时统一到 120 × 160。使用官方随机初始化 ACT 在 CPU 上训练一轮并测独立验证损失。ACT 不消费语言，此项不评估 VLA 微调效果。

每轮的阶段、运行编号、版本和损失写入 `data/e2e/<本轮编号>/report.jsonl`。只有完整通过才返回 0。失败或超时请先按编号查回执，重新执行会新建运行和结果。退出时尝试撤销本轮临时 Key 和清理临时导出。中断后可在工作台按名称后缀 `-capture` 或 `-training` 查找并撤销残留 Key。版本继续保留，再次取数需绑定有效 Key。

`make test-e2e` 仅运行验收程序的离线测试。两条命令都独立于 `make check` 和 `make verify`。

### 添加算子并接入工作流

在 [operator/builtin/tasks.go](../api/service/operator/builtin/tasks.go) 登记算子，执行 `make migrate` 后即可在画布选择对应的单步节点。多个算子在画布上分别添加，连线后选择上游结果。详见[从算子到工作流](../api/service/worknode/README.md)。

## 测试与覆盖率

从仓库根目录运行。除 `make check` 外，下表命令要求 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL，可复用开发库。测试自行创建并清理临时 schema。缺少连接时覆盖率任务会报错。

| 命令            | 检查范围                                                    |
| --------------- | ----------------------------------------------------------- |
| `make verify-workflows-mock` | 使用模拟云服务验证 [8 份工作流样例](../api/router/testdata/workflows/README.md)的执行与文件往返 |
| `make check`    | Go 格式、静态分析和测试，前端格式、测试、生产构建与类型检查 |
| `make test-db`  | 网关、路由、迁移和恢复的 PostgreSQL 集成测试                |
| `make coverage` | Go 跨包语句覆盖率与竞态检测，前端 TypeScript / TSX 行覆盖率 |
| `make verify`   | CI 工程验收，包含静态检查、生产构建和上述两端覆盖率         |

```sh
# 将示例密码换成本地开发库密码
export PILAS_TEST_DATABASE_URL='postgres://pilas:REPLACE_WITH_LOCAL_PASSWORD@127.0.0.1:54110/pilas?sslmode=disable'
make coverage
```

在浏览器打开 `coverage/go.html` 和 `coverage/frontend/lcov-report/index.html` 可逐行查看。Go 统计路由测试跨包调用到的业务代码，前端统计包含测试未加载的源码。CI 检查两份报告是否包含源码路径和执行记录，覆盖率百分比仅供参考。

[GitHub Actions](../.github/workflows/docker.yml) 将 Go profile 和 LCOV 归档 14 天，通过 [OIDC](https://github.com/codecov/codecov-action#using-oidc) 上传至 [Codecov](https://app.codecov.io/gh/sunqirui1987/pi-las)。[覆盖率配置](../codecov.yml) 分别展示整体、后端和前端的变化，另对新增及修改行给出 80% 的参考目标。工程验收和容器测试通过后，推送到 `main` 或版本标签会触发 [GHCR 镜像发布](../deploy/README.md)。

CI 在独立的 Compose 项目中启动控制台及其依赖，等待服务健康检查通过，退出时清理该项目及临时卷。

## 架构选型

参考 qiniu-aicanvas 时，先读 `api/cmd/initadmin/main.go` 的装配，再看 `api/internal/model/models.go` 的实体注册与 `api/internal/service/user/service.go` 的具名构造。PI-LAS 沿用显式注入和按业务拆分，使用 `net/http`、PostgreSQL 与 GORM，不引入 Gin、全局数据库、自动迁移、计费或默认账号。前端依赖方向为 `app → features → adapters / components`。

## 文档

- **产品与交互** · [产品 PRD](../prd/product-prd.md) · [交互 PRD](../prd/ued-prd.md)
- **算子与接入** · [算子设计](engineering/operators.md) · [客户 API](../prd/developer.md) · [工作节点](../api/service/worknode/README.md)
- **工程与运维** · [源码导航](../api/README.md) · [技术 PRD](../prd/technical-prd.md) · [部署手册](../deploy/README.md) · [日志规范](../prd/backend-logging.md) · [工程规范](../AGENTS.md)
