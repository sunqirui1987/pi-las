# PI-LAS 使用指南

[返回首页](../README.md) · [English](guide.en.md) · [开发指南](development.md)

通过 [Docker Compose](../deploy/README.md) 启动工作台。想先了解输出格式，可以直接查看[标注示例](#标注示例)。

[运行工作流](#运行工作流) · [发布训练](#发布训练) · [算子广场](#算子广场) · [本地试读](#本地试读)

## 运行工作流

### 登记数据集并预览录制

1. 将自己的 LeRobot V3 录制目录上传到获准的七牛 Kodo 空间，保留 `meta/`、`data/`、`videos/` 的相对路径。录制已在 Kodo 时可直接使用。
2. 管理员在「平台管理 → 存储管理」配置录制来源，运行完整工作流或校对前还须启用一个独立的七牛结果目录。进入「数据集」，选择直接包含 `meta/info.json` 的目录。登记后选择一条 Episode 和机位，检查视频能否播放。
3. 新建工作流，选择刚登记的数据集，将输入直接连到输出，点击「运行全部」。从输出节点打开新数据集，核对录制和已有标注。直连无需配置模型或火山 LAS，也不会生成新标注。

只想处理一段公开视频时，可直接前往[算子广场](#算子广场)。

### 连接多路数据

![在添加节点菜单中选择输入与输出](images/workflow-input-menu.png)

从同一个输入端口再拖一根线，就能同时运行多个算子。只需要保存各路标注时，直接把它们都连到输出。若下游算子已经连了一个输入，再拖第二路到它的输入端口，就能选择合并方式。

- **合并标注**适合同一批录制。例如 2 条录制分别做物品识别和动作标注，合并后仍有 2 条，每条带两份结果。下游需要哪些字段，在算子面板中选择。两路都改了动作轨道时，选择要显示的主时间线。
- **追加数据集**适合不同批次。在「＋ → 输入与输出」再加一张输入卡，分别选择数据集。2 条接 3 条得到 5 条，可点「上移」调整顺序。重复录制会阻止运行。

![画布示例，厨房 A 的 2 条录制和厨房 B 的 3 条录制追加后共 5 条](images/workflow-append.png)

图中使用模拟数据。右侧「上移」可让厨房 B 的录制排在厨房 A 前面。用「数据集预览」切换查看任一输入和已发布输出。跨来源结果显示原 Episode，点击后播放对应的原视频。[查看三种连线示例](workflows/multi-input.md)。

### 批量生成动作标注

选用有实际操作画面的录制，在画布上连接 **输入数据集 → 交互物品识别 → 动作时序标注 → 候选 SOP 时序标注 → 输出数据集**。

![动作时间轴示意，依次为伸手、抬起和放下](images/action-timeline.webp)

1. **选择视频。** 管理员先配置[支持视频的模型](operators.md#三个视频标注算子)。为各节点选择机位，按实际画面设置物品识别视角。
2. **传递上下文。** 在动作节点的「补充提示来源」中选择同一条 Episode 的物品识别结果。为 SOP 节点绑定动作结果，逐行填写[候选步骤](../api/service/operator/embodiedcaption/soptimeline/examples/input.json)。没有匹配时返回空列表。
3. **控制运行量。** 建议先跑少量录制。每个节点可并行处理 1–4 条 Episode。工作流将这三类视频任务按最长 8 秒分段调用模型，分段可能分别计费，物品编号只在段内有效。
4. **检查结果。** 全部步骤成功才发布共享数据集。明确失败时可定位到具体 Episode 和分段，点击「继续未完成步骤」复用已确认的结果。出现 `MODEL_RESULT_UNKNOWN` 时先向服务商核实，重新运行可能重复计费。

### 校对与交付

在工作流中使用「动作时序标注」，算子会看视频切分动作，并自动为每段生成子任务指令。点片段可以对照画面。需要校对时点「编辑」，在弹窗内调整指令或时间，再点「保存到云端」。保存成功后链接不变，刷新会从七牛重读。已发布的训练版本保留原来的标注。标注弹窗中的「预览草稿」只用于本页核对，离开前请保存。

管理员在「存储管理」设置一个可读写的七牛公共根和官方 HTTPS S3 区域端点。系统按[云端目录规则](engineering/datasets.md#云端存储与恢复)维护共享原视频、录制、工作流结果和训练版本。编辑、运行工作流和发布训练都沿用已登记的视频。

需要单独交付给其他系统时选择「存储与读取 → 导出 LeRobot 文件」。这个操作会在 `output/workflow/exports/` 额外保存媒体。只做训练可直接发布并由 SDK 按需取数。独立交付目录中的文件按以下方式读取。

| 文件                         | 用途                                                                                          |
| ---------------------------- | --------------------------------------------------------------------------------------------- |
| `_SUCCESS.json`              | 按路径、大小和 SHA-256 核验交付文件，再开始下游处理                                           |
| `meta/annotations.jsonl`     | 逐行读取标注，便于抽查或接入自有脚本                                                          |
| `meta/episodes/**/*.parquet` | 读取 `pi_las/action_segments` 和 `pi_las/annotations` 两列，动作时间以当前 Episode 起点为零秒 |

跨来源结果在每个来源子目录下分别保存录制与标注，顶层 `_SUCCESS.json` 记录输出顺序和原始位置。再次导出会核验并复用相同文件。参阅[交付文件读取示例和运行限制](../api/service/dataset/README.md#使用导出文件)。

### 发布训练

进入「发布训练」，选择校对后的数据集，设置接入方式、动作窗口和验证比例。核对[去重结果与质量报告](training.md)后发布。将当前工作台任一有效 API Key 设为训练机环境变量 `PILAS_API_KEY`。按页面示例用 [Python SDK](../sdk/python/README.md) 读取固定版本。

## 标注示例

下表对比同一段[双臂清理桌面视频](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4)的动作标注与 SOP 匹配结果。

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

[![具身标注质检内置示例，左边是电路板操作视频，右边列出逐段判断、漏切证据和修改建议](images/operators.png)](images/operators.png)

缺少大模型或火山数据湖连接时，相关算子会变灰，仍可查看 API 文档和示例。管理员可以从广场顶部直接进入对应设置，其他成员请联系管理员。保存配置后返回广场，或点击「重新检查连接」。

每个算子都能单独测试。点击下表中的算子查看示例 JSON，或在控制台打开「在线测试」修改预填输入。**运行测试会提交真实任务**，涉及外发时需逐次确认，可能产生服务费用。

| 算子                                                                                                           | 能回答的问题                           | 输出                             |
| -------------------------------------------------------------------------------------------------------------- | -------------------------------------- | -------------------------------- |
| [具身数据预检](../api/service/operator/las/precheck/examples/output.json)                                      | 哪些时段出现黑屏等异常？               | 检查项、判定和异常时间区间       |
| [交互物品识别](../api/service/operator/embodiedcaption/objectrecognition/examples/output.json)                 | 哪只机械臂接触了哪个物品？             | 物品实例、左右臂、时间和画面证据 |
| [动作时序标注](../api/service/operator/embodiedcaption/actiontimeline/examples/output.json)                    | 抓取、搬运等动作从何时开始、何时结束？ | 任务描述、技能标签和动作区间     |
| [候选 SOP 时序标注](../api/service/operator/embodiedcaption/soptimeline/examples/output.json)                  | 给定操作步骤中，哪些实际发生了？       | 与候选原文一致的步骤及时间区间   |
| [具身标注质检](../api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | 哪些片段需要拆分或人工复核？           | 分段判定、证据和修改建议         |
| [视觉深度估计](../api/service/operator/las/depth/examples/output.json)                                         | 如何从单目或双目视频提取深度信息？     | 帧数、帧率和产物清单             |

### 数据与外部服务

PI-LAS 的控制台、Go 网关、执行队列和 PostgreSQL 可自托管。成员共用数据集和工作流，在「任务中心」查看本人回执。成员可查看和复制工作台的完整 API Key。平台管理员负责创建和撤销 Key、管理连接。运行前请确认所选服务可以接收对应的视频或链接。

- **物品、动作和 SOP** 使用支持视频输入的 [OpenAI 兼容 Chat Completions 服务](operators.md#三个视频标注算子)。
- **[具身标注质检](operators.md#annotation-quality)** 的五个模板都要指定 `model_name`。可使用预填的默认模型，也可在「模型 ID」中修改。
- **预检和深度估计** 需要管理员在[火山 LAS 北京地域](operators.md#las)配置 `LAS_DEFAULT_API_KEY`。输入可用公网 HTTPS 直链，也可以在「在线测试」上传文件到共享录制空间。

## API 接入

先用[可直接运行的 Submit / Poll 示例](../prd/developer.md#quickstart)提交一段 10 秒的黑屏视频。请平台管理员在「通用 → API Keys」生成程序 API Key（默认 90 天，可自定义天数）。工作台成员均可在有效期内回到该页查看和复制完整 Key。客户端使用 `Authorization: Bearer <令牌>`。云服务密钥仅由网关注入。

| 请求                        | 传入                                                   | 如何处理响应                                                        |
| --------------------------- | ------------------------------------------------------ | ------------------------------------------------------------------- |
| `POST /v1/operators/submit` | 请求头 `Idempotency-Key`，正文 `operator_id` 和 `data` | HTTP 202 表示已受理，保存 `metadata.task_id`                        |
| `POST /v1/operators/poll`   | 原令牌、`operator_id` 和 `task_id`                     | 仅在 `PENDING` 或 `RUNNING` 时隔几秒查询，`COMPLETED` 后读取 `data` |

提交响应丢失时，24 小时内用原幂等键和相同正文重试。同键异参返回 HTTP 409。对照[预检输出](../api/service/operator/las/precheck/examples/output.json)，示例中 `blackScreen` 标记了 0–10 秒。

## 本地试读

[![四个 SO-101 任务的实录画面，依次为方块入盒、打开耳机盒、放笔入杯和推盒](images/so101-tasks.webp)](../deploy/README.md#公开测试数据)

画面截取自 lsalomme 的 [SO-101 录制](../deploy/README.md#公开测试数据)，按 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) 缩放拼排。

在仓库根目录使用 Python 3.10+、uv 和 Make。首次下载约 244 MiB 的公开样例。

```sh
make testdata
python -m pip install "./frontend/public/sdk/pilas_dataset-0.7.0-py3-none-any.whl[video]"
```

```python
from pilas_dataset import Dataset

with Dataset.open_lerobot("test_data/clips/so101-d1v2-cube-pick-place-clip") as data:
    frame = data.episode(0).frame(0, cameras=["front", "wrist"])
    print(frame.instruction)
    print("state", frame.state.shape, "action", frame.action.shape)
    print("front", frame.images["front"].shape, "wrist", frame.images["wrist"].shape)
```

```text
Place the blue cube in the box
state (6,) action (6,)
front (480, 854, 3) wrist (480, 640, 3)
```
