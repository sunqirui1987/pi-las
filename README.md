<h1 align="center">
  <img src="docs/images/pi-las.svg" width="252" alt="PI-LAS">
</h1>

<h3 align="center">可自托管的具身数据工作台</h3>

<p align="center"><strong>从机器人录制中识别物品、标注动作，定位每一步操作发生的时间。</strong></p>

<p align="center">
  用可视化工作流批量标注 LeRobot V3 录制。<br>
  对照原视频校对标注并导出新版本，或通过 API 单独调用算子。
</p>

<p align="center">
  <a href="#docker-部署"><img src="https://img.shields.io/badge/Self--hosted-Yes-0891b2" alt="Self-hosted: Yes"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="License: MIT"></a>
  <a href="prd/developer.md#三个视频标注算子"><img src="https://img.shields.io/badge/Models-OpenAI%20compatible-6842ad" alt="Models: OpenAI compatible"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.25-0891b2?logo=go&amp;logoColor=white" alt="Go 1.25"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Deploy-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Deploy: Docker Compose"></a>
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://img.shields.io/github/actions/workflow/status/sunqirui1987/pi-las/docker.yml?branch=main&amp;label=Code%20Quality&amp;logo=github&amp;logoColor=white" alt="Code Quality"></a>
  <a href="#验证"><img src="https://img.shields.io/badge/codecov-not%20configured-737b86?logo=codecov" alt="codecov: not configured"></a>
</p>

<p align="center"><a href="README.en.md">English</a> · <strong>简体中文</strong></p>

<p align="center">
  <a href="#docker-部署">部署</a> ·
  <a href="#算子广场">算子广场</a> ·
  <a href="#运行工作流">工作流</a> ·
  <a href="prd/developer.md">API 接入</a> ·
  <a href="#本地开发">开发</a> ·
  <a href="#文档">文档</a>
</p>

<p align="center">
  <a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" alt="Deploy on Qiniu" height="36"></a><br>
  <a href="deploy/qiniu/README.md">七牛 LAS 按量计费 · 首次登录与数据保存</a>
</p>

[![工作流画布依次连接输入数据集、交互物品识别、动作时序标注、候选 SOP 时序标注和输出数据集，三个步骤均已完成](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

**双臂清理桌面时，两只夹爪何时交接了绿色塑料瓶？** 图中的工作流先识别瓶子，再标出夹取和递交的时间区间，最后与候选 SOP 步骤匹配。打开结果数据集，就能跳到对应片段，核对动作和时间边界。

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

## 算子广场

想先试一段视频，可以打开算子卡片的「在线测试」，选择示例并修改输入。测试会实际执行，涉及外发时需要逐次确认，可能产生云服务费用。

[![算子广场按视频理解和火山数据湖分类展示七个算子，每张卡片提供 API 接入与在线测试](docs/images/operators.png)](docs/images/operators.png)

管理员在「平台管理」按需配置连接。所有成员都可以运行已登记的算子。

| 要做什么                                | 算子                                          | 所需连接                                                                                           |
| --------------------------------------- | --------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| 找出操作对象、动作区间和匹配的 SOP 步骤 | 交互物品识别、动作时序标注、候选 SOP 时序标注 | [大模型配置](prd/developer.md#三个视频标注算子)，支持视频输入的 OpenAI 兼容 Chat Completions 服务  |
| 检查标注结构，结合视频复核动作          | 具身标注质检                                  | [本地算法与 Seed 模型](prd/developer.md#annotation-quality)，使用大模型配置                        |
| 排查异常片段、遮挡隐私信息或估计深度    | 具身数据预检、隐私信息打码、视觉深度估计      | [火山数据湖](prd/developer.md#las)北京地域的 `LAS_DEFAULT_API_KEY`，自定义预检规则另需 Ark API Key |

**API 接入。** 使用管理员签发的服务令牌。调用 `POST /v1/operators/submit` 时，在请求头中设置 `Idempotency-Key`，在正文中传入算子 ID 和输入。取得任务号后，用原令牌、算子 ID 和任务号调用 `POST /v1/operators/poll` 查询结果。可直接试用[具身数据预检示例](prd/developer.md#quickstart)。

## 运行工作流

成员共用数据集和工作流。打开已有工作流可以继续编辑或运行，卡片显示你最近一次运行的状态。个人任务回执在「任务中心」查看。

[![工作流列表展示新建入口、节点连线缩略图、节点数量和最近运行状态](docs/images/workflows.png)](docs/images/workflows.png)

### 从录制到标注

1. **接入录制。** 管理员在「存储管理」配置七牛录制来源。进入「数据集」，选择 [LeRobot V3 根目录](prd/product-prd.md#数据集)，确认索引后预览各机位的视频。
2. **连接节点。** 按页首示例连接「输入数据集 → 交互物品识别 → 动作时序标注 → 候选 SOP 时序标注 → 输出数据集」。为各节点选择视频机位，在「补充提示来源」中选取上游对同一条 Episode 的输出，最后逐行填写候选步骤。
3. **运行全部。** 在输入节点设置同时处理的 Episode 数量。每段视频会独立调用外部模型，可能产生费用。可从节点卡片查看进度，从运行详情定位到具体的 Episode 和分段。

明确失败后，点击「继续未完成步骤」可复用已确认的成功结果。遇到 `MODEL_RESULT_UNKNOWN` 时，请先向服务提供方核实原请求，重新发起运行可能重复计费。

### 校对与导出

全部步骤成功后，从输出节点打开共享结果数据集。对照视频检查标注覆盖范围和空输出，调整动作区间或编辑其他标注。点击「保存为新数据集」保留原版，校对版可作为下一次工作流的输入。

交付前，管理员需在「存储管理」配置独立的结果目录、七牛官方 HTTPS S3 区域端点和读写权限。在目标版本选择「导出到七牛云」，核验完成后使用页面返回的目录。再次导出会核验并复用相同文件，详见[运行与交付契约](api/service/dataset/README.md)。

## 本地开发

准备 [Go 1.25](go.mod)、Node.js 20.9+、npm、Make 和 Docker Compose。录制预览及相关测试还需要带 `libx264` 的 FFmpeg。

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

### 验证

| 命令           | 检查范围                                                        |
| -------------- | --------------------------------------------------------------- |
| `make check`   | Go 格式、静态分析和测试，以及前端格式、测试、类型检查和生产构建 |
| `make test-db` | 使用 PostgreSQL 验证网关、路由、迁移与恢复                      |
| `make verify`  | 完整工程检查，包含前端检查和全量 Go 竞态测试，使用模拟模型      |

后两项需设置 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL，可复用 `make pg` 启动的开发库。测试自行创建和清理临时 schema，缺少连接时会报错。

[GitHub Actions](.github/workflows/docker.yml) 运行 `make verify` 和容器测试，推送到 `main` 或发布版本标签时将通过验收的镜像发布到 GHCR。当前工作流未向 Codecov 上传覆盖率报告。

## 文档

- **产品与交互** · [产品 PRD](prd/product-prd.md) · [交互 PRD](prd/ued-prd.md)
- **算子与接入** · [算子设计](prd/operator-design.md) · [客户 API](prd/developer.md) · [工作节点](api/service/worknode/README.md)
- **工程与运维** · [技术 PRD](prd/technical-prd.md) · [部署手册](deploy/README.md) · [日志规范](prd/backend-logging.md) · [工程规范](AGENTS.md)

## 许可证

[MIT License](LICENSE) © 2026 PI-LAS contributors
