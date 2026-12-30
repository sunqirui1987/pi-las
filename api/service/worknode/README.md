# 从算子到工作流

每个已登记且声明了 `WorkflowSchema` 的算子生成一个工作节点。节点 ID 为 `system:<算子 ID>`，版本取算子的 `WorkflowSchema.Version`。新算子的输入、输出、转换和投影写在它自己的目录里。要串联多个算子，在画布上添加多张卡片。

## 按功能找代码

| 要做的事                         | 从这里读                                                                                                               |
| -------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| 定义、登记算子                   | [算子开发说明](../operator/README.md)、[唯一发布清单](../operator/builtin/tasks.go)                                    |
| 核对节点生成和版本               | [服务构造](service.go)、[发布校验](release.go)、[节点契约](spec.go)                                                    |
| 排查某项输入的来源               | [binding](binding/) 负责来源校验、录制取值、JSON 路径和请求组装                                                        |
| 排查分段时长、物品编号或时间偏移 | [video](video/) 负责切分、裁剪与合并                                                                                   |
| 排查回执成功但标注写入失败       | [result](result/) 负责类型检查、结果投影与回写                                                                         |
| 跟踪一次运行                     | [计划](plan.go) → [单条编译](compile.go) → [提交与查询](execution.go)。[工作流服务](../workflow/) 管理分支、租约与发布 |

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
4. 新增算子 ID 后运行 `make migrate` 登记，再启动网关。声明下列模板并核对登记后生成 `system:normalize_text` v1。通常无需修改工作流调度、前端或另建节点声明。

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

## 2. 让两个算子传值

在画布上连接「输入数据集 → 交互物品识别 → 动作时序标注 → 输出数据集」。打开「动作时序标注」，在「物品或技能提示」中选择上游物品识别结果。只连线会确定执行顺序，选择来源才会把物品传给动作算子。

假设物品卡片的实例 ID 是 `objects`，动作卡片的 `steps` 内容如下。步骤键固定为 `run`，输出键取自物品节点的契约。

```json
[
  {
    "key": "run",
    "template": "run",
    "bindings": [
      {
        "target": "/prompt_context",
        "source": "upstream",
        "node_id": "objects",
        "output": "embodied_object_recognition"
      }
    ]
  }
]
```

[来源声明](binding/bindings.go)区分固定值、公开录制索引、已有标注、视频机位、默认模型与上游结果。[路径选择](binding/selection.go)保留原始数字精度。读取动作分段时选 `/segments`，读取整个结果时省略 `path`。来源必须是同条 Episode 的已提交结果。

接收方在自己的契约中用 `Accepts` 和 `Convert` 声明业务转换，例如[物品提示](../operator/embodiedcaption/actiontimeline/schema.go)。[组装器](binding/assemble.go)按字段读取值并校验。独立调用示例不作为整批录制的默认输入。

[结果投影](result/projection.go)复用发布检查和真实执行的规则。`SingleText` 展开单元素字符串数组，`JSONResultField` 提取指定字段内的 JSON 文本。单个标注上限 64 KiB。`ActionSegments` 将校验通过的分段写入结果时间轴。只有确定性本地算子可声明 `Reusable` 和稳定的执行修订。

### 让视频算子按段工作

在算子定义的 `EpisodeMapping.WindowKind` 中选择与实际输出一致的 `actions`、`sop` 或 `objects`，其中 `actions` 同时设置 `ActionSegments: true`。沿用三种摘要的字段契约，其他输出形态保持空值，按完整 Episode 处理。新增合并语义需在 [video/windows.go](video/windows.go) 定义区间裁剪和合并规则，在 [release.go](release.go) 检查声明并补跨窗测试。

每条视频按 `ceil(秒数 / 8)` 均分，同一条按时间顺序提交。每段是独立调用和恢复检查点。例如 106.9 秒、两个视频步骤将生成 28 次调用。分段算子返回片段内相对秒数，最后一段负责汇总，后续引用指向汇总位置。交互物品跨段重新编号，不推断物品身份。合并后单项标注仍须在 64 KiB 内。

## 3. 在工作流里使用

画布通过 `GET /internal/work-nodes` 选择节点，通过 `GET /internal/work-nodes/system:embodied_action_timeline?version=2` 读取契约。两者都需要控制台会话。一个输入可连接多个工作节点。各分支汇入同一输出，预览卡不参与执行。

- [工作流预检](../workflow/run/preflight.go)固定输入和运行范围。[工作节点计划](plan.go)按 Episode 展开步骤。[执行器](execution.go)提交和查询子任务，只有同条已提交结果能传给后一步。
- [工作流推进](../workflow/run/worker.go)负责租约和检查点。「运行此节点」重算目标并要求依赖缓存可用。「运行至此」从输入补算到目标。只有「运行全部」成功后发布共享结果。
- 失败时先看节点、Episode 和步骤，再用运行编号关联[后端日志](../../../prd/backend-logging.md)。`MODEL_RESULT_UNKNOWN` 表示派发后无法确认结果。平台不会自动重发。重新运行可能再次产生费用。

## 4. 离线验收

在仓库根目录执行。数据库测试使用本地 PostgreSQL 的临时 schema，先设置 `PILAS_TEST_DATABASE_URL`。视频集成用例在 HTTP 传输层注入替身，无需真实模型凭证。

```sh
go test ./api/service/operator/... ./api/service/worknode/...
go test -count=1 ./api/router -run 'TestWorkflow(TimelineContract|ProjectionNoRedispatch|EpisodeMapping|ObjectActions|VideoRun|AsyncMapping|FieldPreflight|SOP)$'
npm --prefix frontend test
make verify
```

[普通 JSON 传值测试](../../router/workflow_mapping_test.go)覆盖按条传值、类型不符与禁用写接口。[视频测试](../../router/workflow_video_test.go)覆盖两条视频、四次模拟调用、结果回填、接管和不重复派发。新增连线时应同时检查前序值不会串到另一条 Episode，任何一步失败都不能发布整批结果。
