# 视频标注共用流程

[task.go](task.go) 校验视频输入与 HTTPS 链接格式；执行时通过注入的解析器复核域名的全部地址，再用 [VideoInference](inference.go) 调用指定模型。网关不下载媒体，保留原始链接和签名参数；模型服务需要约束实际媒体抓取和重定向。

共享任务补全提示词约束、校验视频时长并规范化标注 JSON。业务场景校验自己的内层数据；最终用字符串字段 `final_summary` 返回标注，按上游实际提供的值附带时长、分辨率和用量。

三个场景共用固定机位的双机械臂清理桌面演示视频，用各自的 JSON 输入说明动作词表、视角或候选任务。示例输出只展示部分片段和字段形态，不代表完整标注结果。

新增场景时，在业务输入中内嵌 `Input`，通过 `Scenario` 提供提示词与业务校验，再用 `NewTask` 组装。现有场景：[动作时序](actiontimeline/README.md)、[交互物品](objectrecognition/README.md)、[候选 SOP](soptimeline/README.md)。模型协议单独实现，参考 [Chat Completions](chatcompletions/README.md)。
