# PI-LAS · 具身数据工作台
PI-LAS 提供独立算子、LeRobot V3 录制管理和可视化工作流。算子自定义 JSON 输入输出，通过 Submit 提交、Poll 查结果。

## Docker 部署

单机部署使用 Docker Compose 和 Python 3.9+。从源码首次启动时，先将邮箱换成实际管理员邮箱。

```sh
cd deploy
python3 init.py --email admin@example.com --port 13000
docker compose -f compose.yaml -f compose.build.yaml build api web
docker compose up -d --wait postgres
docker compose run --rm migrate
docker compose up -d --wait api web
```

打开 <http://127.0.0.1:13000/login>。首次口令在本机 `deploy/private/config.yaml`，保存口令后移除整个 `admin` 段。备份数据库时同时保存 `deploy/private/`。已有部署请按[部署手册](deploy/README.md)升级。

[GitHub Actions](.github/workflows/docker.yml) 对拉取请求执行工程检查和容器测试。推送到 `main` 或发布版本标签时，将通过验收的网关和控制台镜像推送至 GHCR。使用预构建镜像、配置 HTTPS 和备份恢复见[部署手册](deploy/README.md)。

## 本地开发

需要 Go（见 [go.mod](go.mod)）、Node.js 20.9+、npm、Make 和 Docker Compose。录制预览及相关测试还需要带 `libx264` 的 FFmpeg。

复制本地配置：

```sh
cp -n configs/config.example.yaml configs/config.yaml
cp -n configs/postgres.example.yaml configs/postgres.yaml
chmod 600 configs/config.yaml configs/postgres.yaml
```

在 `postgres.yaml` 与 `config.yaml` 的 `database_url` 中设置同一个数据库密码，并在 `config.yaml` 填写 `admin.email`、`admin.name` 和 `admin.password`，供迁移命令初始化首位管理员。实际配置和状态目录不提交。

```sh
make pg
make migrate
make ui-install
make run
```

打开 <http://127.0.0.1:3000/login>。`make migrate` 按 ID 登记随代码发布的算子；登记后所有成员和有效 API Key 均可直接调用。`make run` 同时启动网关和控制台，只读核对数据库结构和算子登记。已有结构与当前定义不匹配时，请改用空 PostgreSQL schema；见[工作台初始化](prd/technical-prd.md#工作台初始化)。

网关启动后，可用 [具身数据预检示例](prd/developer.md#quickstart) 验证提交和查询，也可按[数据集说明](prd/product-prd.md#数据集)登记已有录制并验证预览。

算子、工作流和子算子共用 PostgreSQL 队列。单个网关默认启动 8 个 worker，可在 `configs/config.yaml` 中用 `task_queue.concurrency` 设为 1 至 64；修改后重启网关生效。

具身标注质检使用[本地算法和 Seed 模型](prd/developer.md#annotation-quality)，在「平台管理 → 大模型连接」配置支持该模型的服务。

## 火山数据湖

在「平台管理 → 火山数据湖」保存 `LAS_DEFAULT_API_KEY`，按需填写 Ark API Key。网关固定使用北京地域，凭证由后台加密管理。所有成员均可从「算子广场」直接运行三个 LAS 算子。详见[接入示例](prd/developer.md#las)。本次新增 `pilas_las_connections`，旧结构请另选空 schema 初始化，保留原库。

## 添加算子和组合工作节点

从[开发指南](api/service/worknode/README.md)开始。单个算子在 [operator/builtin/tasks.go](api/service/operator/builtin/tasks.go) 登记后自动生成单步节点。组合节点在 [worknode/builtin](api/service/worknode/builtin) 用 Go 定义。画布只选择节点、连线、配置实例和运行。

## 运行工作流

1. 在「存储管理」配置七牛录制来源与独立结果目录。结果存储需要官方 HTTPS S3 区域端点和读取、写入权限。进入「数据集」选择 LeRobot V3 根目录，确认索引后预览机位。
2. 在画布连好「输入数据集 → 物品识别与动作时序标注 → 输出数据集」。也可以串联两张单步节点卡片，在后一张选用上游的同条输出。输入节点可设并行条数。外部视频算子每段独立调用，可能产生费用。
3. 选择「运行全部」。从卡片看当前进度，从运行详情定位 Episode 和视频分段。明确失败后可点「继续未完成步骤」复用已确认的成功结果。遇到 `MODEL_RESULT_UNKNOWN` 应先与服务提供方核实，发起全新运行可能重复计费。
4. 从输出节点打开结果，检查标注覆盖和空输出，定位视频并校对动作或编辑其他标注。点击「保存为新数据集」保留原版本。校对版可再次作为工作流输入。
5. 在要交付的版本选择「导出到七牛云」。等待核验完成，使用回显的目录。再次提交会核验并复用相同文件。详见[运行与交付契约](api/service/dataset/README.md)。

## 验证

- 日常使用 `make check`，覆盖 Go 格式、静态分析和单元测试，以及前端格式、算子输入和画布测试、类型和生产构建。
- 完整验收使用 `make verify`。先设置 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL。缺少连接时直接报错。该入口包含前端检查和全量 Go 竞态测试，使用独立临时 schema 和模拟模型，不启动开发服务或请求真实云服务。
- 改动涉及路由、事务或恢复时，再用 `make test-db`。将 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL，可使用 `make pg` 已启动的开发库。测试会自动创建和清理临时 schema，无须另建数据库或准备测试账号。

业务与界面：[产品 PRD](prd/product-prd.md) · [交互 PRD](prd/ued-prd.md)

算子开发与调用：[算子设计](prd/operator-design.md) · [客户 API](prd/developer.md)

工程与排障：[技术 PRD](prd/technical-prd.md) · [日志规范](prd/backend-logging.md) · [工程规范](AGENTS.md)
