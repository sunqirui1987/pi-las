# 视频标注共用流程

[input.go](input.go) 校验视频输入与 HTTPS 链接格式。[task.go](task.go) 执行时通过注入的解析器复核域名的全部地址，再用 [VideoInference](inference.go) 调用指定模型。网关不下载媒体，保留原始链接和签名参数；模型服务需要约束实际媒体抓取和重定向。

场景用 `Instructions` 声明可见证据与切分规则，用 `OutputFormat` 声明返回的 JSON 结构。共享任务把输出结构放在调用方补充资料之后，最后给出本次时间边界。模板中的占位符和数字只说明类型。字段、顺序和语义分别由解码器和场景校验器核对。

共享任务校验视频时长，使用 [output.go](output.go) 规范化标注 JSON。业务场景校验自己的内层数据；最终用字符串字段 `final_summary` 返回标注，按上游实际提供的值附带时长、分辨率和用量。

三个场景共用固定机位的双机械臂清理桌面演示视频，用各自的 JSON 输入说明动作词表、视角或候选任务。示例输出只展示部分片段和字段形态，不代表完整标注结果。

新增场景时，在业务输入中内嵌 `Input`，通过 `Scenario` 提供提示词与业务校验，再用 `NewTask` 组装。现有场景：[动作时序](actiontimeline/README.md)、[交互物品](objectrecognition/README.md)、[候选 SOP](soptimeline/README.md)。模型协议单独实现，参考 [Chat Completions](chatcompletions/README.md)。

## 成对维护示例

每个算子在 `definition.go` 中将 `input.go` 与 `output.go` 对应的示例一起发布。三个标注场景的 `examples/input.json` 是 Submit 的 `data`，`examples/output.json` 保存可读的标注对象，发布时统一编码到 `data.final_summary` 字符串中。模型 ID 占位符只用于展示。

[具身标注质检](annotationquality/definition.go)按[模板目录](annotationquality/examples)成对保存输入与完整业务报告，直接作为 Submit 和 Poll 的 `data`。提交前须把每个模板的 `model_name` 改为当前连接支持的模型 ID。这些报告用模拟的模型观察结果与本地规则生成，仅用于说明格式。
