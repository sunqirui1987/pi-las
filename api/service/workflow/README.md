# 工作流服务

画布定义由工作台成员共享。运行、步骤和可复用结果按工作台、工作流和原发起人隔离。算子自行声明字段与业务校验，接入方式见[工作节点开发说明](../worknode/README.md)。

## 从哪里开始读

| 问题                 | 入口                                                                                          | 边界                                                             |
| -------------------- | --------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| 保存、查看、删除画布 | [定义](definition.go)、[工作流列表](directory.go)、[删除](delete.go)                          | 只维护定义、修订和目录。删除不终止已受理运行                     |
| 能否连线和保存       | [画布](graph/canvas.go)、[字段绑定](graph/binding.go)                                         | 允许未接完的草稿，拒绝重复边、环、非法端口和悬空主轨             |
| 哪些分支要运行       | [拓扑](graph/plan.go)、[样本合并](graph/merge.go)                                             | 从目标反向找来源，按样本身份合并，决定每张卡处理哪几条录制       |
| 预检和提交           | [准备](run/prepare.go)、[预检](run/preflight.go)、[受理](run/submit.go)                       | 预检只读，提交重新编译，事务内复查输入和依赖                     |
| 任务何时执行         | [调度](run/schedule.go)、[执行](run/worker.go)、[续跑](run/resume.go)                         | 每条录制等自己的前驱，窗口按序完成，接管复用原任务号             |
| 结果为什么能复用     | [输入指纹](artifact/fingerprint.go)、[产物校验](artifact/output.go)、[固定引用](run/reuse.go) | 只引用同一发起人、同一画布实例且实际输入与执行修订相符的完整结果 |
| 哪里能看到结果       | [本人回执](run/receipt.go)、[发布](run/publish.go)、[录制来源](../dataset/sources.go)         | 仅全量运行成功后原子发布。局部运行不生成数据集                   |

根包不依赖运行包。网关通过具名构造函数装配定义服务与运行服务，两个服务共用注入的[工作流仓储](../../store/workflow_runs.go)。图和产物计算不访问数据库。数据集负责授权、读取、校对与导出。

## 两种多输入

- **同一批录制的不同标注**可以直接连接输出。还有算子要同时使用多路结果时，先连「合并标注」。按 `sample_id` 和 `input_revision` 一一匹配，公共标注按 ID 去重，内容冲突时停止。主动作轨道冲突时在合并处选择来源。下游仍须显式绑定所需字段。
- **不同批次的录制**用「追加数据集」。依次读取保存的入边，保留每路内部顺序。重复录制会阻止整次运行。原 Episode 编号用于取片，新的连续序号用于本次运行与输出。预览、校对和再次运行保留来源，导出按目录拆分，顶层 `_SUCCESS.json` 记录来源目录和输出顺序。

两种节点均不创建算子任务。数据集输入可分叉，一个工作节点只连一路输入。拖动卡片不会改变追加顺序。图中额外输入为 `kind: "input"`，合并和追加分别为 `join` 和 `append`。只有工作节点填写 `ref`。主轨选择保存在汇合节点的 `primary`，直接汇入输出时保存在画布的 `primary`。

## 控制台示例

将固定输入和额外输入 `batch_b` 依次追加后直连输出。其他工作节点也可以接在 `combined` 后面。

```json
{
  "nodes": [
    { "id": "batch_b", "kind": "input", "x": 0, "y": 160 },
    { "id": "combined", "kind": "append", "x": 310, "y": 0 }
  ],
  "edges": [
    { "from": "input", "to": "combined" },
    { "from": "batch_b", "to": "combined" },
    { "from": "combined", "to": "output" }
  ]
}
```

保存定义后向 `POST /internal/workflows/{workflow_id}/preflight` 提交本次选择。示例中的修订和数据集编号需替换为实际值。

```json
{
  "revision": 3,
  "mode": "all",
  "dataset_id": "dataset_a",
  "inputs": { "batch_b": "dataset_b" },
  "parallelism": 2
}
```

检查 `runnable`、`issues`、各节点的 `counts` 和外发上限。运行详情在 `layout.counts` 中保留当次的各路条数，例如输入分别为 2、3 条，追加卡和输出各为 5 条。向同一工作流的 `/runs` 提交相同请求并带上预检的 `basis` 和请求幂等键。局部运行只提交目标用到的来源。若只使用额外输入，主输入 `dataset_id` 留空。输入编号、工作流修订或执行依赖变化后重新预检。

## 升级和验证

1. 停止新受理，等待旧工作流结束。执行 `make migrate`，再启动新网关。在途运行或缺失部分来源表时拒绝升级。迁移只增加[运行输入](../../model/entity/workflow_run_input.go)与[结果来源](../../model/entity/dataset_result_source.go)两张明细表，不改写旧画布。
2. 运行 `make check`。为本地 PostgreSQL 设置 `PILAS_TEST_DATABASE_URL` 后运行 `make test-db`、`make verify-operators-mock` 和 `make verify`，测试自行管理临时 schema。
3. 对照[图与身份测试](graph/merge_test.go)、[调度测试](run/schedule_test.go)、[跨层测试](../../router/workflow_multi_test.go)和[交互示例](../../../prd/workflow-merge-review.html)，核对步骤数、源编号、视频、撤权、回滚和复用。
