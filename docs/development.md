# PI-LAS 开发指南

[返回首页](../README.md) · [English](development.en.md) · [使用指南](guide.md)

## 本地开发

准备 [Go 1.25](../go.mod)、Node.js 24（与 CI 一致）、npm、Make 和 Docker Compose。录制预览及相关测试还需要带 `libx264` 的 FFmpeg。

本地 Make、Docker 和 CI 的构建依赖使用[国内镜像](../prd/technical-prd.md#部署目录与构建依赖)。Make 在当前进程中设置 Go 模块代理，前端读取 `frontend/.npmrc`。单独运行 Go 命令时，可在当前终端设置同一组代理。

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

升级已有工作台时，在原库执行 `make migrate`。命令按[已声明的迁移步骤](../api/migration/incremental.go)保留业务数据、归档已知废弃表并登记新算子。升级会解除单管理员索引限制，原邀请表和算子验证表分别改名为同一 schema 内的 `archive_pilas_invitations` 和 `archive_pilas_operator_verifications`。旧邀请链接失效，请在「平台管理」中直接添加用户并选择平台角色。未识别的额外表保持原样。归档名冲突或缺少未声明可补建的表时，迁移回滚，请核对报错和备份，勿清库重试。

算子、工作流和子算子共用 PostgreSQL 队列。开发配置默认每个网关启动 8 个 worker，可将 `task_queue.concurrency` 设为 1 至 64，重启网关后生效。

### 测试数据和部署命令

在仓库根目录执行 `make test_data`，用 Python 3 下载并校验公开样例到 `test_data/`。这个命令只下载文件。

启动过本地网关并配置录制存储后，执行 `make load-test-data`，按提示登录。命令读取 `configs/config.yaml` 和采集目录，上传缺失文件，登记 8 个数据集，安装 11 条内置工作流并列出各自的输入。重复执行会复用相同内容。使用与命令同版本的网关运行，模型和 LAS 的外发需在工作台单独确认。详见[输入与连接要求](../deploy/README.md#公开测试数据)。

在 Linux AMD64 服务器上从仓库运行 `bash install.sh` 会安装已发布的 Docker 镜像和管理命令。运行 `pi-las info` 核对部署目录和登录地址，再用 `pi-las test_data` 上传到该实例配置的录制来源。已有实例可[单独刷新命令](../deploy/README.md#命令行管理)。`pi-las` 不会启停 `make run` 启动的开发进程。

### 真实链路验收

在运行 `make run` 的开发工作台上，确认七牛录制根、唯一启用的结果根、视频模型和 LAS 已配置。准备 Docker 主机网络和本地 `ros:jazzy-ros-core` 镜像，网关配置 `ros2.runtime: docker`。在另一个交互终端执行以下命令。

```sh
make verify-e2e
```

1. 输入 `E2E` 确认本次写入。命令默认用 uv 和 Python 3.12 准备 [依赖](../scripts/e2e/requirements.txt)，也可用 `E2E_PYTHON=/path/to/python` 指向已安装依赖的环境。使用本机 3000 端口及当前仓库的网关配置。先按导入命令提示验证成员，再登录控制台管理员账号，后一次登录会替换该账号的浏览器会话。运行期间请勿用同一账号再次登录，以免中断验收会话。
2. 导入并核对 8 个样例数据集。分别将两段公开实录通过设备 API 和 ROS 2 DDS 回放到网关，登记封存数据。回放保留原实录轨迹，双机位缩小后转 JPEG，不驱动机械臂。
3. 预检本次导入的 11 条工作流及用第 9 条合并两路采集的额外运行。输入 `RUN` 允许本轮向配置的视频模型和 LAS 发送公开短片、任务及上游标注，最多 10 次模型提交和 4 次 LAS 提交，可能产生费用。取消时已导入的数据与采集仍保留。确认后先提交通过预检的独立画布，再按原编号查回执。第 9 条运行结束后再用同一画布合并两路采集，报告中记为 0。单条工作流失败时继续核对其他任务，整批失败时不发布训练版本。
4. 回读结果，发布采集、子任务和全量三个独立训练版本。通过 SDK 检查轨迹、子任务开关、π0.7 与灵波输入适配和全部 32 条完整录制。采集与子任务版本分别导出为 LeRobot V3，使用官方随机初始化 ACT 在 CPU 上各更新一步并测独立验证损失。ACT 不消费语言，此项不评估 VLA 微调效果。

每轮的阶段、运行编号、版本和损失写入 `data/e2e/<本轮编号>/report.jsonl`。只有完整通过才返回 0。失败或超时请先按编号查回执，重新执行会新建录制、结果和发布，并可能再次计费。正常退出和捕获异常时均尝试撤销本轮临时 Key 和清理临时导出。中断后若有残留 Key，按报告目录名加 `-capture` 或 `-training` 后缀在工作台撤销。版本继续保留，再次取数需绑定有效 Key。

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

参考 qiniu-aicanvas 时，先读 `api/cmd/initadmin/main.go` 的装配，再看 `api/internal/model/models.go` 的实体注册与 `api/internal/service/user/service.go` 的具名构造。PI-LAS 沿用显式注入和按业务拆分，使用 `net/http`、PostgreSQL 与 GORM，不引入 Gin、全局数据库、自动迁移、独立会话表、计费或默认账号。前端依赖方向为 `app → features → adapters / components`。

## 文档

- **产品与交互** · [产品 PRD](../prd/product-prd.md) · [交互 PRD](../prd/ued-prd.md)
- **算子与接入** · [算子设计](engineering/operators.md) · [客户 API](../prd/developer.md) · [工作节点](../api/service/worknode/README.md)
- **工程与运维** · [源码导航](../api/README.md) · [技术 PRD](../prd/technical-prd.md) · [部署手册](../deploy/README.md) · [日志规范](../prd/backend-logging.md) · [工程规范](../AGENTS.md)
