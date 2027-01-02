# API 源码导航

从 [网关装配](cmd/internal/gateway/gateway.go) 看服务如何启动。一次请求依次经过 [router](router)、[handler](handler)、[service](service)，需要持久化时进入 [store](store) 或服务自有的 GORM 查询。

## 按需求找代码

| 需求                             | 入口                                                          | 业务实现                                                                                 |
| -------------------------------- | ------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| 账号创建、登录、改密与停用       | [会话路由](router/console.go)、[管理路由](router/admin.go)    | [account](service/account)                                                               |
| 判断成员、API Key 和平台设置权限 | [认证中间件](router/middleware.go)                            | [auth](auth/policy.go)                                                                   |
| 管理存储、模型、LAS 和 API Key   | [工作台](router/console.go) 和 [管理路由](router/admin.go)    | [admin](service/admin)                                                                   |
| 登记录制、预览、校对或导出       | [数据集接口](handler/dataset.go)                              | [dataset](service/dataset/README.md)、[storage](storage)                                 |
| 新增算子或修改参数与示例         | [发布清单](service/operator/builtin/tasks.go)                 | [operator](service/operator/README.md)                                                   |
| 受理算子并查询回执               | [客户路由](router/public.go)、[控制台路由](router/console.go) | [operatortask](service/operatortask/service.go)                                          |
| 编辑和运行共享画布               | [工作流路由](router/workflows.go)                             | [workflow](service/workflow/README.md)、[worknode](service/worknode/README.md)           |
| 领取任务、执行和接管             | [队列](service/taskqueue/pool.go)                             | [算子执行](service/operatortask/worker.go)、[工作流执行](service/workflow/run/worker.go) |
| 列出本人回执                     | [任务中心](handler/task_center.go)                            | [taskcenter](service/taskcenter/service.go)                                              |

## 共享与隔离

- 管理员直接添加用户，选择成员或平台管理员角色并设置初始密码。所有账号可自行改密，管理员也可重设成员密码。所有成员均可使用已发布的算子，编辑、删除和运行共享工作流。修改画布须匹配当前修订。
- 所有启用成员可在工作台查看并复制完整的客户 API Key。仅平台管理员可创建和撤销 API Key、管理成员和配置连接。
- 在线测试直接提交控制台任务，涉及外发时逐次确认。客户请求使用 Bearer API Key。任务按工作台、发起人和用途查询，后台接管仍须复核原身份和执行依赖。
- [实体](model/entity) 和 [迁移注册](migration/schema.go) 定义当前结构。网关只读检查，表结构不匹配时保留原库。初始化与验证方式见 [技术 PRD](../prd/technical-prd.md#工作台初始化)。

[路由测试](router) 使用 [独立 PostgreSQL schema](testutil/testdb)。[本地问候夹具](testutil/greeting) 只供测试，生产发布清单不包含它。
