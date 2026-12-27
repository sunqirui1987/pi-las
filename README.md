# PI-LAS · 具身数据工作台

PI-LAS 是共享的具身数据工作台。成员登记和预览 LeRobot V3 录制，在工作流画布串联代码注册的算子。每个数据集处理节点接收一份完整录制，返回一份可作为下一节点输入的录制。

首个算子 **具身语义标注**（`las_embodied_caption@v1`）以 Episode 为单位，向 OpenAI 兼容接口发送选定相机的短视频，生成任务描述、交互物品、动作起止时间和 skill 标签；原始数据保留，标注作为 JSON 文件追加到输出数据集。

## 本地启动

需要 Go（以 [go.mod](go.mod) 为准）、Node.js 20.9+、npm、Make 和 Docker Compose。数据集视频预览、具身语义标注和数据库集成测试还需要带 `libx264` 的 FFmpeg。请在运行 Go 网关或集成测试的环境中安装：

```sh
# macOS（Homebrew）
brew install ffmpeg

# Debian / Ubuntu
sudo apt-get update && sudo apt-get install -y ffmpeg
```

检查 `ffmpeg` 是否在 `PATH` 中，以及是否支持 H.264 编码：

```sh
ffmpeg -hide_banner -loglevel error -f lavfi -i color=s=16x16 -frames:v 1 -c:v libx264 -f null -
```

Go 网关直接调用 `ffmpeg` 切片。LeRobot 元数据和 Parquet 由 Go 读取，测试直接使用 [录制样例](data/README.md)。

```sh
cp -n configs/config.example.yaml configs/config.yaml
cp -n configs/postgres.example.yaml configs/postgres.yaml
chmod 600 configs/config.yaml configs/postgres.yaml
make pg
make migrate
make ui-install
make run
```

打开 <http://127.0.0.1:3000/login>。服务启动只检查结构。首次使用请在配置中指定空 PostgreSQL schema，再运行 `make migrate` 初始化当前表和配置中的首位管理员。结构不匹配时须选择新的空 schema。实际配置及其状态目录不得提交。

## 使用流程

1. 管理员在「存储管理」配置录制来源和结果保存区，在「大模型配置」保存 OpenAI 兼容 API Base URL 与 API Key。
2. 在「数据集」登记已上传的 LeRobot V3 录制，可使用[仓库的合成样例](data/README.md)。
3. 管理员在「算子广场 → 具身语义标注」选择完整录制和测试结果区，确认发送各 Episode 的视频片段。测试成功后启用该版本；独立测试产物不进入共享数据集。连接轮换后需重新测试。
4. 在「工作流」连接「数据集输入 → 具身语义标注」，保存版本并选择输入与结果保存区运行。完整数据包当前限 32 MiB；FFmpeg 负责按相机时间窗切片。

## 工程与协议

| 位置                               | 职责                                    |
| ---------------------------------- | --------------------------------------- |
| [api](api)                         | Go 网关、业务、GORM 持久化和存储访问    |
| [frontend/src](frontend/src)       | Next.js 控制台、React Flow 画布和适配器 |
| [prd](prd)、[contracts](contracts) | 产品设计、OpenAPI 和契约校验            |

客户运行协议以 [OpenAPI](prd/openapi.json) 和实际路由为准，接入说明见[客户 API 指南](prd/developer.md)。模型请求格式与模型 ID 见[技术 PRD](prd/technical-prd.md#formal-model)。本地验证使用明确的模型和存储替身，真实网关与云存储需另行验收。

## 验证

- `make check`：Go 与前端静态检查、测试和构建。
- `make test-db`：用专用 PostgreSQL 验证真实路由、事务和恢复。
- `make test-ui`：运行 Playwright；会创建测试记录。
- 本地或云服务替身不能替代真实云端验收。

将 `PILAS_TEST_DATABASE_URL` 设为专用测试 PostgreSQL 的连接串，再运行 `make test-db`。浏览器回归需预先安装 Chromium（`cd frontend && npx playwright install chromium`），并连接隔离测试控制台；账号环境变量见 [Playwright 配置](frontend/playwright.config.ts) 和[登录夹具](frontend/e2e/login.ts)。

继续阅读：[工程规范](AGENTS.md) · [产品 PRD](prd/product-prd.md) · [交互 PRD](prd/ued-prd.md) · [技术 PRD](prd/technical-prd.md)
