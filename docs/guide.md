# PI-LAS 使用指南

[返回首页](../README.md) · [English](guide.en.md) · [开发指南](development.md)

通过[七牛 LAS](../deploy/qiniu/README.md) 或 [Docker Compose](../deploy/README.md) 启动工作台。想先了解输出格式，可以直接查看[标注示例](#标注示例)。

## 运行工作流

### 先用两条录制跑通数据集

这条路径需要七牛云 Kodo 录制来源，无需配置模型或火山 LAS。仅想试一段公开视频时，可直接前往[算子广场](#算子广场)。

1. 将[示例数据集](../api/router/testdata/embodied-caption-demo)整个目录上传到获准的七牛空间，保留 `meta/`、`data/`、`videos/` 的相对路径。示例包含 2 条模拟机械臂录制，共 144 帧，帧率为 12 FPS。
2. 管理员在「平台管理 → 存储管理」配置录制来源。进入「数据集」，选择直接包含 `meta/info.json` 的目录。登记后打开前置相机，确认两条 Episode 均可预览。
3. 新建工作流，选择刚登记的数据集，将输入直接连到输出，点击「运行全部」。成功后从输出节点打开新数据集，核对两条录制。直连会校验录制并保留原有标注，不会生成新标注。

### 批量生成动作标注

选用有实际操作画面的录制，在画布上连接 **输入数据集 → 交互物品识别 → 动作时序标注 → 候选 SOP 时序标注 → 输出数据集**。

![动作时间轴示意，依次为伸手、抬起和放下](images/action-timeline.webp)

1. **选择视频。** 管理员先配置[支持视频的模型](../prd/developer.md#三个视频标注算子)。为各节点选择机位，按实际画面设置物品识别视角。
2. **传递上下文。** 在动作节点的「补充提示来源」中选择同一条 Episode 的物品识别结果。为 SOP 节点绑定动作结果，逐行填写[候选步骤](../api/service/operator/embodiedcaption/soptimeline/examples/input.json)。没有匹配时返回空列表。
3. **控制运行量。** 建议先跑少量录制。每个节点可并行处理 1–4 条 Episode。工作流将这三类视频任务按最长 8 秒分段调用模型，分段可能分别计费，物品编号只在段内有效。
4. **检查结果。** 全部步骤成功才发布共享数据集。明确失败时可定位到具体 Episode 和分段，点击「继续未完成步骤」复用已确认的结果。出现 `MODEL_RESULT_UNKNOWN` 时先向服务商核实，重新运行可能重复计费。

### 校对与交付

在结果数据集对照原视频检查动作轨道、时间空档和空输出。调整区间或修改标注后，点击「保存为新数据集」。原始录制和上一版结果都会保留，校对版可以继续作为工作流输入。

管理员配置独立的七牛结果目录、官方 HTTPS S3 区域端点和读写权限后，选择「导出到七牛云」。在返回的目录中按用途读取文件。

| 文件                         | 用途                                                                                          |
| ---------------------------- | --------------------------------------------------------------------------------------------- |
| `_SUCCESS.json`              | 按路径、大小和 SHA-256 核验交付文件，再开始下游处理                                           |
| `meta/annotations.jsonl`     | 逐行读取标注，便于抽查或接入自有脚本                                                          |
| `meta/episodes/**/*.parquet` | 读取 `pi_las/action_segments` 和 `pi_las/annotations` 两列，动作时间以当前 Episode 起点为零秒 |

再次导出会核验并复用相同文件。参阅[交付文件读取示例和运行限制](../api/service/dataset/README.md#使用导出文件)。

## 标注示例

**双臂清理桌面时，哪只夹爪在什么时候拿起了绿瓶？** 打开[原始视频](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4)，跳到第 16 秒，就能对照仓库中的两份示例输出。

| 视频时间 | [动作时序标注](../api/service/operator/embodiedcaption/actiontimeline/examples/output.json) | [匹配到的候选 SOP 步骤](../api/service/operator/embodiedcaption/soptimeline/examples/output.json) |
| -------- | ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| 2–6 秒   | `Move` · 画面右侧夹爪带动浅色圆柱垃圾桶移动                                                 | 调整浅色圆柱垃圾桶在桌面上的位置                                                                  |
| 16–18 秒 | `Pick` · 画面左侧夹爪夹住绿色塑料瓶并抬离桌面                                               | 从桌面夹起绿色塑料瓶                                                                              |

**标注员**可以直接跳到动作区间，对照多个机位调整起止时间。**数据工程师**可以把同一套流程应用到整批 Episode（单条录制），保留每步结果。**算法团队**可以从 Parquet 读取动作区间，或通过 API 把单个算子接到已有处理流程。

想看质检如何定位问题？在另一段[电路板操作视频](../frontend/public/operators/embodied_annotation_quality_check/before.mp4)中，5 段标注有 4 段通过。[质检报告](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json)指出第 3 段（7.70–21.93 秒）包含多个操作阶段，建议按实际动作边界拆分。查看这些样例无需部署或调用模型。

在仓库根目录用 `jq` 筛出需要复核的片段，直接得到片段编号、起止秒数和问题类型。

```sh
jq -r '.result.segment_results[] | select(.verdict != "PASS") |
  [.segment_id, .start, .end, .issues[].issue_type] | @tsv' \
  api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json
# board-03    7.7    21.933333    missing_split
```

## 算子广场

每个算子都能单独测试。点击下表中的算子查看示例 JSON，或在控制台打开「在线测试」修改预填输入。**运行测试会提交真实任务**，涉及外发时需逐次确认，可能产生服务费用。

| 算子                                                                                                           | 能回答的问题                           | 输出                             |
| -------------------------------------------------------------------------------------------------------------- | -------------------------------------- | -------------------------------- |
| [具身数据预检](../api/service/operator/las/precheck/examples/output.json)                                      | 哪些时段出现黑屏等异常？               | 检查项、判定和异常时间区间       |
| [交互物品识别](../api/service/operator/embodiedcaption/objectrecognition/examples/output.json)                 | 哪只机械臂接触了哪个物品？             | 物品实例、左右臂、时间和画面证据 |
| [动作时序标注](../api/service/operator/embodiedcaption/actiontimeline/examples/output.json)                    | 抓取、搬运等动作从何时开始、何时结束？ | 任务描述、技能标签和动作区间     |
| [候选 SOP 时序标注](../api/service/operator/embodiedcaption/soptimeline/examples/output.json)                  | 给定操作步骤中，哪些实际发生了？       | 与候选原文一致的步骤及时间区间   |
| [具身标注质检](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | 哪些片段需要拆分或人工复核？           | 分段判定、证据和修改建议         |
| [隐私信息打码](../api/service/operator/las/privacy/examples/output.json)                                       | 怎样遮挡卡证、屏幕、车牌等敏感区域？   | 检测 JSON 和可选的打码 MP4       |
| [视觉深度估计](../api/service/operator/las/depth/examples/output.json)                                         | 如何从单目或双目视频提取深度信息？     | 帧数、帧率和产物清单             |

### 数据与外部服务

PI-LAS 的控制台、Go 网关、执行队列和 PostgreSQL 可自托管。成员共用数据集和工作流，在「任务中心」查看本人回执。管理员管理连接和服务令牌。运行前请确认所选服务可以接收对应的视频或链接。

- **物品、动作和 SOP** 使用支持视频输入的 [OpenAI 兼容 Chat Completions 服务](../prd/developer.md#三个视频标注算子)。
- **具身标注质检** 结合本地规则与 [Seed 2.1 Pro](../prd/developer.md#annotation-quality) 复核视频。
- **预检、打码和深度估计** 需要[火山 LAS 北京地域](../prd/developer.md#las)的 `LAS_DEFAULT_API_KEY`，自定义预检另需 Ark API Key。七牛可提供可读的视频链接，**打码输出必须写入授权的火山 TOS 目录**。转存七牛需另行复制，详见[打码参数和存储说明](../prd/developer.md#隐私信息打码)。

## API 接入

先用[可直接运行的 Submit / Poll 示例](../prd/developer.md#quickstart)提交一段 10 秒的黑屏视频。管理员签发 PI-LAS 服务令牌，客户端使用 `Authorization: Bearer <令牌>`。云服务密钥仅由网关注入。

| 请求                        | 传入                                                   | 如何处理响应                                                        |
| --------------------------- | ------------------------------------------------------ | ------------------------------------------------------------------- |
| `POST /v1/operators/submit` | 请求头 `Idempotency-Key`，正文 `operator_id` 和 `data` | HTTP 202 表示已受理，保存 `metadata.task_id`                        |
| `POST /v1/operators/poll`   | 原令牌、`operator_id` 和 `task_id`                     | 仅在 `PENDING` 或 `RUNNING` 时隔几秒查询，`COMPLETED` 后读取 `data` |

提交响应丢失时，24 小时内用原幂等键和相同正文重试。同键异参返回 HTTP 409。对照[预检输出](../api/service/operator/las/precheck/examples/output.json)，示例中 `blackScreen` 标记了 0–10 秒。
