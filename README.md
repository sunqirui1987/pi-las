# PI-LAS · 具身数据工作台
PI-LAS 提供独立算子、LeRobot V3 录制管理和可视化工作流。算子自定义 JSON 输入输出，通过 Submit 提交、Poll 查结果。

## 本地启动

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

打开 <http://127.0.0.1:3000/login>。`make migrate` 按 ID 登记随代码发布的算子；登记后即可在算子广场浏览，独立调用资格仍需单独验证。`make run` 同时启动网关和控制台，只读核对数据库结构和算子登记。已有结构与当前定义不匹配时，请改用空 PostgreSQL schema；见[工作台初始化](prd/technical-prd.md#工作台初始化)。

网关启动后，可用 [Hello World](prd/developer.md#hello-world) 验证提交和查询，也可用[录制样例](data/README.md)验证数据集预览。

算子、工作流和子算子共用 PostgreSQL 队列。单个网关默认启动 8 个 worker，可在 `configs/config.yaml` 中用 `task_queue.concurrency` 设为 1 至 64；修改后重启网关生效。

## 添加算子和组合工作节点

从[开发指南](api/service/worknode/README.md)开始。单个算子在 [operator/builtin/tasks.go](api/service/operator/builtin/tasks.go) 登记后自动生成单步节点。组合节点在 [worknode/builtin](api/service/worknode/builtin) 用 Go 定义。画布只选择节点、连线、配置实例和运行。

## 运行工作流

工作流默认可运行。准备一个当前账号可读取的录制数据集，画布连通后即可提交运行。

1. 在「工作流」列表创建工作流，打开画布，将「输入数据集」的输出端口连到「输出数据集」的输入端口。这个流程无需添加算子，改动会自动保存。
2. 点击「运行全部」并选择输入数据集。提交前先保存当前画布，数据集选择仅用于本次运行。
3. 运行成功后，从输出节点打开「查看结果数据集」。输出节点和顶部运行菜单都能在画布内弹窗查看运行记录。

## 验证

- 日常使用 `make check`，覆盖 Go 格式、静态分析和单元测试，以及前端格式、算子输入和画布测试、类型和生产构建。
- 完整验收使用 `make verify`。先设置 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL。缺少连接时直接报错。该入口包含前端检查和全量 Go 竞态测试，使用独立临时 schema 和模拟模型，不启动开发服务，不写入线上资格。
- 改动涉及路由、事务或恢复时，再用 `make test-db`。将 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL，可使用 `make pg` 已启动的开发库。测试会自动创建和清理临时 schema，无须另建数据库或准备测试账号。

业务与界面：[产品 PRD](prd/product-prd.md) · [交互 PRD](prd/ued-prd.md)

算子开发与调用：[算子设计](prd/operator-design.md) · [客户 API](prd/developer.md)

工程与排障：[技术 PRD](prd/technical-prd.md) · [日志规范](prd/backend-logging.md) · [工程规范](AGENTS.md)
