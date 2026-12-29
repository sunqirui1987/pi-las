<h1 align="center">
  <img src="docs/images/pi-las.svg" width="252" alt="PI-LAS">
</h1>

<h3 align="center">专为具身智能团队打造的开源数据处理工作台</h3>

<p align="center">
  <strong>把机器人操作视频变成带动作时间轴、可逐段校对的 LeRobot 数据集。</strong><br>
  接入多机位录制，批量识别交互物品、标注动作、匹配 SOP，校对后导出新版本。
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a></p>

<p align="center">
  <a href="#标注示例">看样例</a> ·
  <a href="#docker-部署">立即部署</a> ·
  <a href="#运行工作流">跑通工作流</a> ·
  <a href="#算子广场">七个算子</a> ·
  <a href="#api-接入">API 接入</a> ·
  <a href="#测试与覆盖率">测试覆盖率</a>
</p>

<p align="center">
  <a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" alt="Deploy on Qiniu" height="36"></a><br>
  <a href="deploy/qiniu/README.md">七牛 LAS 按量计费 · 首次登录与数据保存</a>
</p>

[![PI-LAS 工作流画布，从输入数据集经过物品识别、动作标注和 SOP 匹配，生成输出数据集](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

## 标注示例

**双臂清理桌面时，哪只夹爪在什么时候拿起了绿瓶？** 打开[原始视频](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4)，跳到第 16 秒，就能对照仓库中的两份示例输出。

| 视频时间 | [动作时序标注](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) | [匹配到的候选 SOP 步骤](api/service/operator/embodiedcaption/soptimeline/examples/output.json) |
| -------- | ---------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| 2–6 秒   | `Move` · 画面右侧夹爪带动浅色圆柱垃圾桶移动                                              | 调整浅色圆柱垃圾桶在桌面上的位置                                                               |
| 16–18 秒 | `Pick` · 画面左侧夹爪夹住绿色塑料瓶并抬离桌面                                            | 从桌面夹起绿色塑料瓶                                                                           |

**标注员**可以直接跳到动作区间，对照多个机位调整起止时间。**数据工程师**可以把同一套流程应用到整批 Episode（单条录制），保留每步结果。**算法团队**可以从 Parquet 读取动作区间，或通过 API 把单个算子接到已有处理流程。

想看质检如何定位问题？在另一段[电路板操作视频](frontend/public/operators/embodied_annotation_quality_check/before.mp4)中，5 段标注有 4 段通过。[质检报告](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json)指出第 3 段（7.70–21.93 秒）包含多个操作阶段，建议按实际动作边界拆分。查看这些样例无需部署或调用模型。

在仓库根目录用 `jq` 筛出需要复核的片段，直接得到片段编号、起止秒数和问题类型。

```sh
jq -r '.result.segment_results[] | select(.verdict != "PASS") |
  [.segment_id, .start, .end, .issues[].issue_type] | @tsv' \
  api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json
# board-03    7.7    21.933333    missing_split
```

## Docker 部署

首次从源码部署需要 Docker Compose v2 和 Python 3.9+。在仓库根目录执行以下命令，先把示例邮箱换成管理员邮箱。

```sh
cd deploy
python3 init.py --email admin@example.com --port 13000
docker compose -f compose.yaml -f compose.build.yaml build api web
docker compose up -d --wait postgres
docker compose run --rm migrate
docker compose up -d --wait api web
```

打开 [控制台](http://127.0.0.1:13000/login)，使用上述邮箱和 `deploy/private/config.yaml` 中的初始口令登录。妥善保存口令后，删除配置中的整个 `admin` 段。备份数据库时一并保存 `deploy/private/` 和 `deploy/.env`。

使用预构建镜像、配置 HTTPS、升级或恢复已有部署，请参阅[单机部署手册](deploy/README.md)。

## 运行工作流

### 先用两条录制跑通数据集

这条路径需要七牛云 Kodo 录制来源，无需配置模型或火山 LAS。仅想试一段公开视频时，可直接前往[算子广场](#算子广场)。

1. 将[示例数据集](api/router/testdata/embodied-caption-demo)整个目录上传到获准的七牛空间，保留 `meta/`、`data/`、`videos/` 的相对路径。示例包含 2 条模拟机械臂录制，共 144 帧，帧率为 12 FPS。
2. 管理员在「平台管理 → 存储管理」配置录制来源。进入「数据集」，选择直接包含 `meta/info.json` 的目录。登记后打开前置相机，确认两条 Episode 均可预览。
3. 新建工作流，选择刚登记的数据集，将输入直接连到输出，点击「运行全部」。成功后从输出节点打开新数据集，核对两条录制。直连会校验录制并保留原有标注，不会生成新标注。

### 批量生成动作标注

选用有实际操作画面的录制，按页首画布连接 **输入数据集 → 交互物品识别 → 动作时序标注 → 候选 SOP 时序标注 → 输出数据集**。

1. **选择视频。** 管理员先配置[支持视频的模型](prd/developer.md#三个视频标注算子)。为各节点选择机位，按实际画面设置物品识别视角。
2. **传递上下文。** 在动作节点的「补充提示来源」中选择同一条 Episode 的物品识别结果。为 SOP 节点绑定动作结果，逐行填写[候选步骤](api/service/operator/embodiedcaption/soptimeline/examples/input.json)。没有匹配时返回空列表。
3. **控制运行量。** 建议先跑少量录制。每个节点可并行处理 1–4 条 Episode。工作流将这三类视频任务按最长 8 秒分段调用模型，分段可能分别计费，物品编号只在段内有效。
4. **检查结果。** 全部步骤成功才发布共享数据集。明确失败时可定位到具体 Episode 和分段，点击「继续未完成步骤」复用已确认的结果。出现 `MODEL_RESULT_UNKNOWN` 时先向服务商核实，重新运行可能重复计费。

[![共享工作流列表，卡片显示节点、连线和本人最近一次运行状态](docs/images/workflows.png)](docs/images/workflows.png)

### 校对与交付

在结果数据集对照原视频检查动作轨道、时间空档和空输出。调整区间或修改标注后，点击「保存为新数据集」。原始录制和上一版结果都会保留，校对版可以继续作为工作流输入。

管理员配置独立的七牛结果目录、官方 HTTPS S3 区域端点和读写权限后，选择「导出到七牛云」。在返回的目录中按用途读取文件。

| 文件                         | 用途                                                                                          |
| ---------------------------- | --------------------------------------------------------------------------------------------- |
| `_SUCCESS.json`              | 按路径、大小和 SHA-256 核验交付文件，再开始下游处理                                           |
| `meta/annotations.jsonl`     | 逐行读取标注，便于抽查或接入自有脚本                                                          |
| `meta/episodes/**/*.parquet` | 读取 `pi_las/action_segments` 和 `pi_las/annotations` 两列，动作时间以当前 Episode 起点为零秒 |

再次导出会核验并复用相同文件。参阅[交付文件读取示例和运行限制](api/service/dataset/README.md#使用导出文件)。

## 算子广场

每个算子都能单独测试。点击下表中的算子查看示例 JSON，或在控制台打开「在线测试」修改预填输入。**运行测试会提交真实任务**，涉及外发时需逐次确认，可能产生服务费用。

| 算子                                                                                                        | 能回答的问题                           | 输出                             |
| ----------------------------------------------------------------------------------------------------------- | -------------------------------------- | -------------------------------- |
| [具身数据预检](api/service/operator/las/precheck/examples/output.json)                                      | 哪些时段出现黑屏等异常？               | 检查项、判定和异常时间区间       |
| [交互物品识别](api/service/operator/embodiedcaption/objectrecognition/examples/output.json)                 | 哪只机械臂接触了哪个物品？             | 物品实例、左右臂、时间和画面证据 |
| [动作时序标注](api/service/operator/embodiedcaption/actiontimeline/examples/output.json)                    | 抓取、搬运等动作从何时开始、何时结束？ | 任务描述、技能标签和动作区间     |
| [候选 SOP 时序标注](api/service/operator/embodiedcaption/soptimeline/examples/output.json)                  | 给定操作步骤中，哪些实际发生了？       | 与候选原文一致的步骤及时间区间   |
| [具身标注质检](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | 哪些片段需要拆分或人工复核？           | 分段判定、证据和修改建议         |
| [隐私信息打码](api/service/operator/las/privacy/examples/output.json)                                       | 怎样遮挡卡证、屏幕、车牌等敏感区域？   | 检测 JSON 和可选的打码 MP4       |
| [视觉深度估计](api/service/operator/las/depth/examples/output.json)                                         | 如何从单目或双目视频提取深度信息？     | 帧数、帧率和产物清单             |

[![算子广场提供七个算子的样片、参数说明、在线测试和 API 接入入口](docs/images/operators.png)](docs/images/operators.png)

### 数据与外部服务

PI-LAS 的控制台、Go 网关、执行队列和 PostgreSQL 可自托管。成员共用数据集和工作流，在「任务中心」查看本人回执。管理员管理连接和服务令牌。运行前请确认所选服务可以接收对应的视频或链接。

- **物品、动作和 SOP** 使用支持视频输入的 [OpenAI 兼容 Chat Completions 服务](prd/developer.md#三个视频标注算子)。
- **具身标注质检** 结合本地规则与 [Seed 2.1 Pro](prd/developer.md#annotation-quality) 复核视频。
- **预检、打码和深度估计** 需要[火山 LAS 北京地域](prd/developer.md#las)的 `LAS_DEFAULT_API_KEY`，自定义预检另需 Ark API Key。七牛可提供可读的视频链接，**打码输出必须写入授权的火山 TOS 目录**。转存七牛需另行复制，详见[打码参数和存储说明](prd/developer.md#隐私信息打码)。

## API 接入

先用[可直接运行的 Submit / Poll 示例](prd/developer.md#quickstart)提交一段 10 秒的黑屏视频。管理员签发 PI-LAS 服务令牌，客户端使用 `Authorization: Bearer <令牌>`。云服务密钥仅由网关注入。

| 请求                        | 传入                                                   | 如何处理响应                                                        |
| --------------------------- | ------------------------------------------------------ | ------------------------------------------------------------------- |
| `POST /v1/operators/submit` | 请求头 `Idempotency-Key`，正文 `operator_id` 和 `data` | HTTP 202 表示已受理，保存 `metadata.task_id`                        |
| `POST /v1/operators/poll`   | 原令牌、`operator_id` 和 `task_id`                     | 仅在 `PENDING` 或 `RUNNING` 时隔几秒查询，`COMPLETED` 后读取 `data` |

提交响应丢失时，24 小时内用原幂等键和相同正文重试。同键异参返回 HTTP 409。对照[预检输出](api/service/operator/las/precheck/examples/output.json)，示例中 `blackScreen` 标记了 0–10 秒。

## 本地开发

准备 [Go 1.25](go.mod)、Node.js 24（与 CI 一致）、npm、Make 和 Docker Compose。录制预览及相关测试还需要带 `libx264` 的 FFmpeg。

在仓库根目录复制本地配置。

```sh
cp -n configs/config.example.yaml configs/config.yaml
cp -n configs/postgres.example.yaml configs/postgres.yaml
chmod 600 configs/config.yaml configs/postgres.yaml
```

为 `postgres.yaml` 的 `POSTGRES_PASSWORD` 和 `config.yaml` 的 `database_url` 设置相同的数据库密码。在 `config.yaml` 填写 `admin.email`、`admin.name` 和 `admin.password`，供迁移命令初始化首位管理员。请勿提交实际配置和状态目录。

```sh
make pg
make migrate
make ui-install
make run
```

打开 [开发控制台](http://127.0.0.1:3000/login)。`make migrate` 初始化空工作台并登记随代码发布的算子。`make run` 启动网关和控制台，只读核对数据库结构和算子登记。已有结构不匹配时，请保留原库，另选空 PostgreSQL schema，详见[工作台初始化](prd/technical-prd.md#工作台初始化)。

算子、工作流和子算子共用 PostgreSQL 队列。开发配置默认每个网关启动 8 个 worker，可将 `task_queue.concurrency` 设为 1 至 64，重启网关后生效。

### 添加算子和组合工作节点

在 [operator/builtin/tasks.go](api/service/operator/builtin/tasks.go) 登记算子，执行 `make migrate` 后即可在画布选择对应的单步节点。要将固定顺序的多个步骤组合为一张卡片，在 [worknode/builtin](api/service/worknode/builtin) 用 Go 定义组合节点。详见[从算子到工作流](api/service/worknode/README.md)。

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

[GitHub Actions](.github/workflows/docker.yml) 将 Go profile 和 LCOV 归档 14 天，通过 [OIDC](https://github.com/codecov/codecov-action#using-oidc) 上传至 [Codecov](https://app.codecov.io/gh/sunqirui1987/pi-las)。首次成功上传 `main` 报告后，页首徽章才有基线。[覆盖率配置](codecov.yml) 分别展示整体、后端和前端的变化，另对新增及修改行给出 80% 的参考目标。工程验收和容器测试通过后，推送到 `main` 或版本标签会触发 [GHCR 镜像发布](deploy/README.md)。

## 文档

- **产品与交互** · [产品 PRD](prd/product-prd.md) · [交互 PRD](prd/ued-prd.md)
- **算子与接入** · [算子设计](prd/operator-design.md) · [客户 API](prd/developer.md) · [工作节点](api/service/worknode/README.md)
- **工程与运维** · [源码导航](api/README.md) · [技术 PRD](prd/technical-prd.md) · [部署手册](deploy/README.md) · [日志规范](prd/backend-logging.md) · [工程规范](AGENTS.md)

## 许可证

[MIT License](LICENSE) © 2026 PI-LAS contributors
