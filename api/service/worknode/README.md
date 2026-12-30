# 从算子到工作流

以「物品识别与动作时序标注」为例。画布上放一张工作节点卡片。同条 Episode 先识别物品再标动作，不同条可以并行。每条的 `objects` 只传给本条的动作算子。运行全部成功后，新数据集包含两个输出字段和动作时间轴。源录制保持不变。

| 要做的改动       | 写在哪里                                                                                                          | 对外约定                                                                |
| ---------------- | ----------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| 新增一次计算     | [operator](../operator/README.md) 下的业务包，在 [builtin/tasks.go](../operator/builtin/tasks.go) 登记            | `TaskDefinition` 说明输入输出，`TaskExecutor` 实现一次调用              |
| 组合多个算子     | [builtin/object_actions.go](builtin/object_actions.go) 同级新建文件，在 [builtin/nodes.go](builtin/nodes.go) 列出 | `Definition` 固定 ID、版本、参数和步骤顺序                              |
| 组合多个工作节点 | 画布「＋ → 工作节点」，选择、连线、绑定输入                                                                       | [workflow.Node](../workflow/graph.go) 保存实例 ID、版本引用、参数和绑定 |

## 1. 新增算子

以新建本地文本算子 `normalize_text` 为例，目录参考[动作时序标注](../operator/embodiedcaption/actiontimeline)。

```text
api/service/operator/
  normalizetext/
    definition.go 算子声明与成对示例
    examples/
      input.json  业务输入
      output.json 对应的成功输出
    schema.go     本算子的工作流模板、字段和转换
    input.go      输入规则
    output.go     输出规则
    task.go       构造和执行
    task_test.go  正常值、错误类型、边界值、结果 JSON
    README.md     输入输出样例、依赖、限制和失败语义
  builtin/
    tasks.go      只在 releases() 增加一个条目
```

1. 定义 `Definition() operator.TaskDefinition`，填写唯一 ID、名称、`InputType`、合法的 JSON 示例 `ExamplePair.ExampleInput` 与 `ExamplePair.ExampleOutput`。对象的 `Parameters` 应与实际字段名一致。需要自定义默认输出键时设置 `EpisodeMapping.Output`。
2. 在业务包实现 [TaskExecutor](../operator/task_executor.go)。`ValidateInput(json.RawMessage) error` 做纯校验。`Submit(context.Context, operator.TaskCall) (operator.Submission, error)` 从 `call.Input` 读取一条输入，返回 JSON `Output` 或上游 `UpstreamID`，二选一。`Poll(context.Context, operator.PollCall) (operator.PollResult, error)` 只查询原编号，同步算子遇到续查应明确报错。
3. 在 `releases` 的返回清单中将 `normalizetext.Definition` 与构造函数配对。视频算子参照 `actiontimeline` 从装配入口接收模型和地址解析器。
4. 新增算子 ID 后运行 `make migrate` 登记，再启动网关。声明下列模板并核对登记后生成 `system:normalize_text` v1。通常无需修改工作流调度、前端或组合声明。

以下为 `normalizetext/schema.go` 的工作流声明。在 `Definition()` 的返回值中填写 `Workflow: workflowSchema(),`。文本来源由成员选择。根路径为空，必填字段未绑定时允许保存草稿，预检会阻止运行。

```go
// workflowSchema 将单条输入文本转换为可供下游选择的文本结果。
func workflowSchema() *operator.WorkflowSchema {
    return &operator.WorkflowSchema{
        Version: 1,
        Templates: []operator.WorkflowTemplate{{
            ID:   "run",
            Name: "文本规范化",
            Inputs: []operator.Field{
                {Label: "原文", Type: "string", Required: true, Min: 1, Max: 256},
            },
            Outputs: []operator.Field{
                {Label: "规范文本", Type: "string"},
            },
        }},
    }
}
```

外部依赖由服务端装配。使用受控机位的模板声明 `/video`、对象输入、模型依赖与外发内容，并实现 `EpisodeValidator`。按窗合并的视频算子还需声明 `EpisodeVideo`。沿用[共享视频任务](../operator/embodiedcaption/task.go)可复用片段校验和派发检查点。自行实现外发时，应在发请求前成功调用 `call.BeforeDispatch(ctx)`。执行依赖、幂等与恢复由 [operatortask](../operatortask) 管理。

## 2. 用代码组合工作节点

复制 [object_actions.go](builtin/object_actions.go)，修改函数名、节点 ID、名称和步骤，在同包 `Definitions()` 返回的切片中加入该函数调用。只组合已有算子时直接重启网关，无须登记新算子或写数据库。

下面是示例的核心部分。第一步用默认视频输入，第二步继续读取当前 Episode 的视频，并将第一步输出传给 `prompt_context`。

```go
[]worknode.Step{
    {
        OperatorID: objectrecognition.Definition().ID,
        Source:     worknode.SourceEpisode,
        Output:     "objects",
    },
    {
        OperatorID: actiontimeline.Definition().ID,
        Source:     worknode.SourcePrevious,
        Field:      "objects",
        Target:     "/prompt_context",
        Output:     "actions",
    },
}
```

| `Step.Source`     | 还要填写 | 当前 Episode 的值                              |
| ----------------- | -------- | ---------------------------------------------- |
| `SourceEpisode`   | 无       | 按算子声明自动映射                             |
| `SourcePrevious`  | `Field`  | 本节点更早一步的 `Output`                      |
| `SourceParameter` | `Field`  | `Spec.Parameters` 中声明、由画布实例填写的参数 |
| `SourceLiteral`   | `Text`   | 固定字符串，画布的 literal 则保存原生 JSON     |

网关启动时使用纯校验器检查算子输入示例，并用实际的结果映射检查输出示例。测试用模型名只用于校验字段，不会发起调用。

节点 ID、参数名和输出键遵循 `^[a-z][a-z0-9_]{0,47}$`。版本从 1 开始。每个节点有 1 至 8 步、最多 8 个参数，输出键不能重复。错误引用、重复版本、缺失算子会阻止网关启动。变更步骤语义时新增版本，原有回执保留。添加菜单显示最高版本，现有画布显式升级。算子自身计算或映射变化时更新 `Dependency.ConfigRevision`。

默认输入由每个模板的 `Inputs` 声明。`Source` 指定默认来源，`Select` 选择公开索引路径。`PerEpisode` 要求批量运行时逐条取值。转换由接收方声明 `Accepts` 和 `Convert`，例如[动作提示](../operator/embodiedcaption/actiontimeline/schema.go)。`Project` 在写入共享结果前提取本算子允许公开的业务摘要。不要把独立示例当成整批样本的默认输入。

画布以 `steps[].key` 对应步骤，`template` 选择模板，`bindings[]` 逐项指定 `target`、`source` 和该来源需要的字段。见[质检绑定示例](../../../prd/operator-workflow-design.md)。[编译器](compile.go)核对模板和同条依赖，[组装器](assemble.go)读取已提交结果并转换。[结果投影](projection.go)同时用于发布检查和运行。

输出见 [plan.go](plan.go) 的 `stepOutput`。字符串直接取文本，其他结果默认保留 JSON。`SingleText` 展开单元素字符串数组，`JSONResultField` 提取指定字段内的 JSON 文本。单个标注上限 64 KiB。`ActionSegments` 将校验通过的分段写入结果时间轴。只有确定性本地算子才可声明 `Reusable` 和稳定的执行修订。

### 从结构化输出中选字段

`Step.Select` 是可选的 JSON Pointer。`SourceEpisode` 从公开的 Episode 索引开始，例如 `/tasks/0`。`SourcePrevious` 从本节点前一步的输出开始。假设第一步名为 `actions`，第二步是接收字符串的自定义算子，可以这样只取任务描述。

```go
worknode.Step{
    OperatorID: "normalize_text",
    Source:     worknode.SourcePrevious,
    Field:      "actions",
    Select:     "/task_description",
    Output:     "normalized",
}
```

`Select` 最长 512 字节、16 层，`~0` 和 `~1` 分别表示波浪号和斜线。缺少字段、数组下标越界或输入契约不匹配时停止该条处理。画布改用其他来源后不应用原选择器。参见[选择器](selection.go)和[测试](windows_test.go)。

### 让视频算子按段工作

在算子定义的 `EpisodeMapping.WindowKind` 中选择与实际输出一致的 `actions`、`sop` 或 `objects`，其中 `actions` 同时设置 `ActionSegments: true`。沿用三种摘要的字段契约，其他输出形态保持空值，按完整 Episode 处理。新增合并语义需在 [windows.go](windows.go) 定义区间裁剪和合并规则，在 [service.go](service.go) 检查声明并补跨窗测试。

每条视频按 `ceil(秒数 / 8)` 均分，同一条按时间顺序提交。每段是独立调用和恢复检查点。例如 106.9 秒、两个视频步骤将生成 28 次调用。分段算子返回片段内相对秒数，最后一段负责汇总，后续引用指向汇总位置。交互物品跨段重新编号，不推断物品身份。合并后单项标注仍须在 64 KiB 内。

## 3. 在工作流里使用

画布通过 `GET /internal/work-nodes` 选择节点，通过 `GET /internal/work-nodes/object_actions?version=2` 读取步骤和输入契约。两者都需要控制台会话。组件只改实例的参数和输入绑定。需要分开重跑两段处理时，在画布放两张单步卡片，把第二张的输入绑定到第一张的结果。

- [工作流预检](../workflow/preflight.go)固定输入和运行范围。[工作节点计划](plan.go)按 Episode 展开步骤。[执行器](execution.go)提交和查询子任务，只有同条已提交结果能传给后一步。
- [工作流推进](../workflow/run_worker.go)负责租约和检查点。「运行此节点」重算目标并要求依赖缓存可用。「运行至此」从输入补算到目标。只有「运行全部」成功后发布共享结果。
- 失败时先看节点、Episode 和步骤，再用运行编号关联[后端日志](../../../prd/backend-logging.md)。`MODEL_RESULT_UNKNOWN` 表示派发后无法确认结果。平台不会自动重发。重新运行可能再次产生费用。

## 4. 离线验收

在仓库根目录执行。数据库测试使用本地 PostgreSQL 的临时 schema，先设置 `PILAS_TEST_DATABASE_URL`。视频集成用例在 HTTP 传输层注入替身，无需真实模型凭证。

```sh
go test ./api/service/operator/... ./api/service/worknode/...
go test -count=1 ./api/router -run 'TestWorkflow(TimelineContract|ProjectionNoRedispatch|EpisodeMapping|ObjectActions|VideoRun|AsyncMapping|FieldPreflight|SOP)$'
npm --prefix frontend test
make verify
```

[普通 JSON 组合测试](../../router/workflow_mapping_test.go)覆盖按条传值、类型不符与禁用写接口。[视频测试](../../router/workflow_video_test.go)覆盖两条视频、四次模拟调用、结果回填、接管和不重复派发。添加新组合时应同时检查前序值不会串到另一条 Episode，任何一步失败都不能发布整批结果。
