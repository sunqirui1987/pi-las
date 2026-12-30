# 内置算子发布

[tasks.go](tasks.go) 将每个算子的 `Definition` 与构造函数配对，是网关和迁移共用的发布清单。`IDs` 校验声明并返回代码清单。`Tasks` 使用网关注入的依赖绑定声明与可执行实例。迁移前由 [CheckRelease](../../worknode/builtin/nodes.go) 复用算子与节点构造校验，检查示例、投影和组合后才登记。

新增算子在业务目录实现声明和执行，在此登记一次。运行 `make migrate` 发布新 ID；网关启动只读核对登记，任务服务按实际连接执行。
