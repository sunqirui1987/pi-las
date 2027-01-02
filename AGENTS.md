# PI-LAS 工程约定

## 设计依据

按任务查阅 [PRD 索引](prd/README.md)和相关实现。设计评审阶段只改文档。实施中如需调整产品行为、技术框架或模块边界，把已采纳的设计与验收条件写入对应 PRD，并删去被替代的说明。

| 改动 | 依据 |
| --- | --- |
| 产品行为与界面 | [产品 PRD](prd/product-prd.md) · [交互 PRD](prd/ued-prd.md) |
| 架构与模块 | [技术 PRD](prd/technical-prd.md) · [API 源码导航](api/README.md) |
| 客户 API 与 SDK | [客户路由](api/router/public.go) · [开发者接入](prd/developer.md) · [设备协议](prd/hardware-api.md) · [Python SDK](sdk/python/README.md) |
| 采集、存储与训练数据 | [数据集架构](docs/engineering/datasets.md) · [训练发布](docs/training.md) |
| 算子与工作流 | [算子设计](docs/engineering/operators.md) · [工作流执行](api/service/workflow/README.md) |

客户 API 与控制台内部接口各自维护。客户协议变更应同步实现、文档、示例和契约测试。

## 技术框架

- **后端**使用 [Go](go.mod) 和 `net/http`，按 Router → Handler → Service → 仓储分层。Handler 负责传输校验与响应，Service 负责业务与权限。网关显式注入依赖，统一管理 HTTP 和后台执行器的生命周期。
- **前端**使用 Next.js App Router、React、TypeScript 和 Prettier，版本以 [package.json](frontend/package.json) 和锁文件为准。依赖方向为 `app → features → adapters / components`。适配器统一处理 API 协议。
- **持久化**使用 PostgreSQL 和 GORM。租约、幂等、事务和复用查询放在 `api/store`。通过 [make migrate](Makefile) 显式执行结构变更，保留业务数据。网关启动只校验结构与算子登记。七牛对象存储 I/O 在数据库事务外完成。
- **权限与日志**以[技术 PRD](prd/technical-prd.md#身份与资源)为准。身份来自认证上下文，共享资源按 `workspace_id` 查询。日志和错误按[后端日志指南](prd/backend-logging.md)脱敏。

## 开发与验证

本地开发和测试使用 [Makefile](Makefile)，操作见[开发指南](docs/development.md)。代码改动运行 `make check`，涉及数据库的关键路径使用本地 PostgreSQL 运行 `make test-db`。真实链路通过 `make demo` 单独运行。部署和恢复查阅[部署手册](deploy/README.md)。
