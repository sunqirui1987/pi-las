# PI-LAS 开发指南

[返回首页](../README.md) · [English](development.en.md) · [使用指南](guide.md)

## 本地开发

准备 [Go 1.25](../go.mod)、Node.js 24（与 CI 一致）、npm、Make 和 Docker Compose。录制预览及相关测试还需要带 `libx264` 的 FFmpeg。

本地 Make、Docker、CI 和七牛部署统一使用[国内镜像](../prd/technical-prd.md#部署目录与构建依赖)。Make 在当前进程中设置 Go 模块代理，前端读取 `frontend/.npmrc`。单独运行 Go 命令时，可在当前终端设置同一组代理。

```sh
export GOPROXY='https://goproxy.cn|https://mirrors.aliyun.com/goproxy'
export GOSUMDB='sum.golang.org https://goproxy.cn/sumdb/sum.golang.org'
```

首次开发时在仓库根目录执行以下命令。它只复制缺少的配置样例，已有的 `configs/config.yaml` 和 `configs/postgres.yaml` 原样保留。

```sh
make config
```

为 `postgres.yaml` 的 `POSTGRES_PASSWORD` 和 `config.yaml` 的 `database_url` 设置相同的数据库密码。在 `config.yaml` 填写 `admin.email`、`admin.name` 和 `admin.password`，供首次部署创建管理员。请勿提交实际配置和状态目录。

```sh
make pg
make migrate
make ui-install
make run
```

后续启动只需确保数据库运行，再执行 `make run` 或 `make ui`。登录使用数据库保存的账号。完成首次登录后可以从本地配置删除整个 `admin` 段。

打开 [开发控制台](http://127.0.0.1:3000/login)，也可以使用同端口的 [localhost](http://localhost:3000/login)。两个地址的 Cookie 独立，切换地址需重新登录。`make run` 只读核对必需表和算子登记，额外表不阻塞启动。

升级已有工作台时，在原库执行 `make migrate`。命令按[已声明的迁移步骤](../prd/technical-prd.md#工作台初始化)保留业务数据、归档已知废弃表并登记新算子。升级会解除单管理员索引限制，原邀请表和算子验证表分别改名为同一 schema 内的 `archive_pilas_invitations` 和 `archive_pilas_operator_verifications`。旧邀请链接失效，请在「平台管理」中直接添加用户并选择平台角色。未识别的额外表保持原样。归档名冲突或缺少未声明可补建的表时，迁移回滚，请核对报错和备份，勿清库重试。

算子、工作流和子算子共用 PostgreSQL 队列。开发配置默认每个网关启动 8 个 worker，可将 `task_queue.concurrency` 设为 1 至 64，重启网关后生效。

### 添加算子和组合工作节点

在 [operator/builtin/tasks.go](../api/service/operator/builtin/tasks.go) 登记算子，执行 `make migrate` 后即可在画布选择对应的单步节点。要将固定顺序的多个步骤组合为一张卡片，在 [worknode/builtin](../api/service/worknode/builtin) 用 Go 定义组合节点。详见[从算子到工作流](../api/service/worknode/README.md)。

## 一次验收算子和工作流

**不调用云服务**时，按下方测试说明设置本地 `PILAS_TEST_DATABASE_URL`，安装 FFmpeg，执行 `make verify-operators-mock`。命令使用临时 PostgreSQL schema、实际控制台路由和后台队列。七牛读写、模型推理和火山请求使用测试替身，无需启动开发网关或填写云密钥。

**真实调用**使用已启动的网关。在仓库根目录执行以下命令。首次运行会生成权限为 0600 的 `configs/acceptance.yaml` 并在配置未填时停止。按[配置样例](../configs/acceptance.example.yaml)填好后，重复同一个命令即可。

```sh
make verify-operators
```

1. 填入 `gateway`、控制台 `origin`、管理员 `email` 与 `password`。登录会替换该账号的原会话。使用 HTTPS 或本机回环 HTTP，部署在同一 HTTPS 原点时两处填同一地址。
2. 为 `video_url` 提供允许模型与 LAS 读取的七牛公网 HTTPS 短视频。链接不能带签名或查询参数，部分工作流会在共享画布保存该链接。质检用例沿用电路板示例标注，建议用 `quality_video_url` 指定对应的七牛样片。留空时使用同一视频，核验执行与报告结构，质检结论可以为不通过。
3. 填已登记的源录制 `dataset_id`，或在 `recording` 填空间与包含 `meta/info.json` 的 LeRobot V3 目录。目录以斜杠结尾。程序会匹配已有授权和登记，缺少登记时先预检再创建。可指定 `camera`，留空选择首个机位。在 `result` 填独立的七牛结果空间和目录。
4. 已有服务连接会复用。缺少连接时，填写 `model` 的 HTTPS 地址、密钥和默认模型，`las_default_api_key`，以及对应七牛空间的密钥对和地址。录制支持下载域名或七牛 HTTPS S3 端点，结果只用七牛 HTTPS S3 端点。已有模型未指定默认值时，填写 `model.default_model` 供本轮使用。验收用的默认模型需支持视频理解和文本生成。
5. 确认录制允许外发及费用后，将 `confirm_external` 设为 `true`。**建议使用只有一两条短录制的专用目录**。每次执行都会提交新任务、创建验收画布并保留结果。程序不改动其他工作流。每条工作流处理整份输入，长视频按窗口计次，成功后将包含录制和标注的结果数据集导出到七牛。

| 范围 | 真实七牛验收 | 隔离模拟验收 |
| --- | --- | --- |
| 独立算子，含质检的五个模板 | 6 个算子，10 次调用 | 6 个算子，10 次调用 |
| 单步工作流 | 6 条 | 6 条 |
| 物品识别与动作时序组合节点、物品识别 → 动作时序 → SOP 跨节点传值 | 2 条 | 2 条 |

视频标注节点读取每条 Episode 的实际片段。LAS 和质检节点接受完整 JSON，每条 Episode 会分别调用一次指定样片。深度估计用临时产物链接，七牛导出保留回执中的链接，不复制上游深度文件。

准备失败时不会提交算子。执行期间某一项失败会继续其余项，最终返回非零状态。按输出的任务号、运行号和请求号查任务中心或服务日志。中断或超时不会取消已受理任务，也不会自动重发，重跑前请先核对原回执。

## 测试与覆盖率

从仓库根目录运行。除 `make check` 外，下表命令要求 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL，可复用开发库。测试自行创建并清理临时 schema。缺少连接时覆盖率任务会报错。

| 命令            | 检查范围                                                    |
| --------------- | ----------------------------------------------------------- |
| `make check`    | Go 格式、静态分析和测试，前端格式、测试、生产构建与类型检查 |
| `make test-db`  | 网关、路由、迁移和恢复的 PostgreSQL 集成测试                |
| `make coverage` | Go 跨包语句覆盖率与竞态检测，前端 TypeScript / TSX 行覆盖率 |
| `make verify`   | CI 工程验收，包含静态检查、生产构建和上述两端覆盖率         |

```sh
# 将示例密码换成本地开发库密码
export PILAS_TEST_DATABASE_URL='postgres://pilas:REPLACE_WITH_LOCAL_PASSWORD@127.0.0.1:54110/pilas?sslmode=disable'
make coverage
```

在浏览器打开 `coverage/go.html` 和 `coverage/frontend/lcov-report/index.html` 可逐行查看。Go 统计路由测试跨包调用到的业务代码，前端统计包含测试未加载的源码。**CI 要求 Go 语句覆盖率超过 85%，前端行覆盖率超过 80%。** 任一项未达标，`make verify` 失败并阻止发布。

[GitHub Actions](../.github/workflows/docker.yml) 将 Go profile 和 LCOV 归档 14 天，通过 [OIDC](https://github.com/codecov/codecov-action#using-oidc) 上传至 [Codecov](https://app.codecov.io/gh/sunqirui1987/pi-las)。[覆盖率配置](../codecov.yml) 分别展示整体、后端和前端的变化，另对新增及修改行给出 80% 的参考目标。工程验收和容器测试通过后，推送到 `main` 或版本标签会触发 [GHCR 镜像发布](../deploy/README.md)。

### 容器验收

在仓库根目录运行以下命令。验收脚本用独立的 Compose 项目和临时卷检查初始化失败重试、同源登录、权限、视频编码、网关重建和备份恢复，退出时清理本次项目。无需云服务凭证。

```sh
docker compose build api web
python3 -m scripts.verify_compose
```

## 文档

- **产品与交互** · [产品 PRD](../prd/product-prd.md) · [交互 PRD](../prd/ued-prd.md)
- **算子与接入** · [算子设计](../prd/operator-design.md) · [客户 API](../prd/developer.md) · [工作节点](../api/service/worknode/README.md)
- **工程与运维** · [源码导航](../api/README.md) · [技术 PRD](../prd/technical-prd.md) · [部署手册](../deploy/README.md) · [日志规范](../prd/backend-logging.md) · [工程规范](../AGENTS.md)
