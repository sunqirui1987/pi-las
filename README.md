# PI-LAS · 具身数据工作台

PI-LAS 在共享工作台登记、预览和处理共享存储中的 LeRobot V3 录制。正式处理统一为“一个完整数据集进、一个完整数据集出”；Episode 和相机只用于预览及大模型受控测试。

## 能力与状态

| 能力              | 产品定义                                     | 当前状态                                                 |
| ----------------- | -------------------------------------------- | -------------------------------------------------------- |
| 数据集            | 登记真实目录、预览 Episode、创建 TARGET      | 已接通                                                   |
| 工作流            | 一个源、至少一个算子的线性链，运行完整数据集 | 路由、runner、数据服务和控制台已实现并通过本地测试       |
| 普通 API 算子测试 | 完整输入与存储 TARGET，保留管理员 TEST 回执  | 内部 `/runs`、快照和原子回执已实现并通过本地测试         |
| 大模型算子测试    | 真实数据集的单 Episode、相机和逐次外发确认   | 现有 `/tests` 已接通，结果隔离                           |
| 客户 API          | 一个通用 API Key 运行算子与真实工作流        | `/runs` 路由、OpenAPI 和本地验证已对齐；真实云端尚未验收 |

算子登记后保持 `UNAVAILABLE`。只有该精确当前版本的独立测试成功，系统才原子启用它；旧测试不自动启用新版本。普通测试把产物暂存到所选存储 TARGET，但不发布共享数据集，唯一产品记录是原 TEST 回执。正式运行完整包上限为 32 MiB。已发布结果再次用作输入时，按它的固定快照核对结果对象修订；任一对象被修改时拒绝运行。真实云部署尚未验收。

## 本地启动

需要 Go（以 [go.mod](go.mod) 为准）、Node.js 20.9+、npm、Make 和 Docker Compose；视频与 LeRobot 验证另需 FFmpeg、Python 3.12 和固定 SDK。

```sh
cp -n configs/config.example.yaml configs/config.yaml
cp -n configs/postgres.example.yaml configs/postgres.yaml
chmod 600 configs/config.yaml configs/postgres.yaml
make pg
make migrate
make ui-install
make run
```

打开 <http://127.0.0.1:3000/login>。服务启动只检查结构，迁移和首位管理员初始化必须显式执行 `make migrate`。实际配置及其状态目录不得提交。

## 使用流程

1. 管理员配置可读源、结果区和客户自动化读授权。
2. 成员选择真实 LeRobot V3 录制根登记输入，并创建获准 TARGET。平台不复制源对象，也不提供虚构样本。
3. 画布只从“数据集输入”和算子广场添加节点。工作流为一个源后接至少一个已启用算子的无分支线性链。
4. 运行时选择完整输入和 TARGET；服务端固定快照，处理全部 Episode，以回执报告步骤与输出。
5. 每个业务算子版本都有测试入口。普通 API 算子测试完整数据集；大模型测试单 Episode 派生证据。数据集输入节点不能独立测试。

仓库的 [LeRobot 样例](data/README.md) 只用于开发验证。

## 工程与协议

| 位置                               | 职责                                    |
| ---------------------------------- | --------------------------------------- |
| [api](api)                         | Go 网关、业务、GORM 持久化和存储访问    |
| [frontend/src](frontend/src)       | Next.js 控制台、React Flow 画布和适配器 |
| [prd](prd)、[contracts](contracts) | 产品设计、OpenAPI 和契约校验            |

客户运行协议以 [OpenAPI](prd/openapi.json) 和实际路由为准，接入说明见[客户 API 指南](prd/developer.md)。算子侧协议见[算子服务 OpenAPI](prd/operator-service.openapi.json)。当前实现已通过本地测试，尚未完成真实存储、普通算子和七牛AI智能体云端部署验收。

## 验证

- `make check`：Go 与前端静态检查、测试和构建。
- `make test-integration`：用专用 PostgreSQL 验证真实路由、事务和恢复。
- `make test-ui`：运行 Playwright；会创建测试记录。
- 本地或云服务替身不能替代真实云端验收。

运行完整集成测试或重建录制样例前，安装 FFmpeg，并用 Python 3.12 创建隔离环境：

```sh
python3.12 -m venv /tmp/pilas-lerobot-sdk
. /tmp/pilas-lerobot-sdk/bin/activate
python -m pip install 'lerobot==0.4.4'
ffmpeg -version
```

将 `PILAS_TEST_DATABASE_URL` 设为专用测试 PostgreSQL 的连接串，再运行 `make test-integration`。浏览器回归需预先安装 Chromium（`cd frontend && npx playwright install chromium`），并连接隔离测试控制台；账号环境变量见 [Playwright 配置](frontend/playwright.config.ts) 和[登录夹具](frontend/e2e/login.ts)。

继续阅读：[工程规范](AGENTS.md) · [产品 PRD](prd/product-prd.md) · [交互 PRD](prd/ued-prd.md) · [技术 PRD](prd/technical-prd.md) · [七牛AI智能体](prd/managed-agents.md)
