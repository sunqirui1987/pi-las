# 发布训练数据

发布时在七牛 `output/train/` 固定清单，沿用原视频、轨迹和标注修订。重复发布相同内容只增加授权记录。需要离线文件时由 SDK 在训练机生成独立目录，格式示例见 [LeRobotDataset v3.0 数据格式](../prd/lerobot.md)。

在「发布训练」选择就绪数据集，直接预检。训练器示例按需展开，通用发布无需填写字段映射。发布后自动进入调用页，已发布的版本从「发布记录 → 调用数据集」进入同一页面。接入指南按模型筛选可用版本，另提供本地读取示例。从「通用 → API Keys」复制任一有效的工作台 Key，通过 `PILAS_API_KEY` 注入训练机。训练机用[Python SDK](../sdk/python/README.md)拉取固定版本中实际需要的分片。使用已有本地 LeRobot V3 目录时可直接读取。

## 重复的录制如何处理

例如同一批 8 条录制和两个各含 8 条的标注结果，全部选中后显示 24 条输入、16 条副本、8 条唯一示范。确认去重仅影响当前发布。部分重叠时保留每个来源独有的示范。

- 以平台原始录制身份和示范编号识别重复，同一身份修订不一致则停止。同一视频复制到不同物理目录不会通过画面相似度自动合并。
- 按选择顺序保留第一次出现的轨迹，同一示范的主轨不同或有明确清空时，预检要求选择主轨并重新核对，发布后固定选择。其他来源的标注与时间线保留在 SDK 的 `episode.label["supplements"]` 中。
- 跨来源去重后，机型、帧率、机位、分辨率、状态与动作轴顺序、声明单位相同的数据归为一组。各组按整组示范数计算验证条数，四舍五入，从末尾预留。正比例且至少两条时最少留一条，只有一条时全部训练。不同任务之间不跨界拼接动作窗口。
- 版本摘要覆盖来源顺序、录制和标注修订、参数、划分与质量。重新发布产生新记录。源被撤权、删除或修订变化时读取会停止。需长期复现时，应另外保留源对象版本和训练环境。

例如 10 次独立录制结构一致，预留 20% 时得到 8 条训练与 2 条验证。加入另一台不同结构的机器人仍只需发布一次。多组时 `sources[].groups` 和 `lengths` 位置对应，组号从 1 开始，0 代表已排除副本。

## 按发布版本导出

在调用页展开「导出 LeRobot V3」，使用已安装的 SDK 和任一有效工作台 Key 执行。

```bash
python -m pilas_dataset --url "$PILAS_BASE_URL" --plan "$PILAS_PLAN" --export-lerobot pilas-data
```

单组生成 `train/` 和有验证数据时的 `validation/`。多组在 `group-001/` 等目录内分别生成。根目录的 `release.json` 记录编号、修订和各来源入选位置。各目录按自身帧计算逐轴统计。训练和验证归一化都使用同组训练统计。多个机型可共享发布编号，不应直接拼入同一训练批次。

标准导出针对有机型、整数帧率、RGB 机位、状态、动作和任务指令的数据。示范索引通过 `pi_las/` 扩展列保留工作流标注、动作段和去重时的补充标注。只有生效的子任务指令额外进入语言列。原始采集时间列随帧保留。训练器需要的机位别名、位置轴选择和归一化配置由训练端处理。

## 算子如何参与训练

只用总任务时，可以从录制直接发布。动作监督始终来自设备发出的真实控制命令 `action`。只拍了视频的示范可以做标注和筛查，仍缺少训练动作策略所需的控制轨迹。

| 算子 | 发布后能读到什么 | 训练用途 |
| --- | --- | --- |
| 动作时序标注 | 主时间线的起止秒数、技能、观察描述和每段必填的 `subtask` | 将当前步骤作为附加指令。例如「夹起蓝瓶」 |
| 候选 SOP 时序标注 | 匹配到的候选步骤及区间 | 无主轨时可复制为子任务草稿，逐段核对后保存。保留原始 SOP |
| 交互物品识别 | `episode.interactions(t)` 返回第 t 帧的物品类别、实例与交互证据 | 按对象选样或制作辅助标签。实例编号仅在本条标注内有效 |
| 具身标注质检 | 工作流保留判定和统计。REVIEW、REJECT 提示复核 | 训练前核对指令、对象或时间是否吻合。逐段证据见算子回执 |
| 具身数据预检 | 工作流保留检查名、状态及计数。异常、未检查或出错时提示复核 | 定位需要重看或重采的示范。摘要不提供逐帧剔除掩码 |
| 视觉深度估计 | 工作流只保留产物文件名和可用的帧数 | 核对产物。训练用深度像素还需获得实际文件，确认单位、标定、机位及帧对齐 |

**如何标注。** 在播放栏点「编辑时间轴」直接建轨，或先运行「动作时序标注」再校对时间和指令。只追加录制不会生成新指令。没有现成动作段时，可从候选 SOP 点「复制到时间轴编辑」。点「保存到云端」，从当前数据集发布训练，已发布的版本继续读取原标注，预检时核对子任务覆盖帧数。同一录制出现多条冲突时间线时，在预检中明确选择主轨。只有作为工作流结果保存并选入发布的算子输出才随数据交付。单独在线测试不会修改数据集。

**校对连续性。** 动作轨记录实际发生的区间，子任务轨显示每帧读到的指令。先看首帧缺口，再逐段检查动作结束后的延续。目标已明确时可把指令提前到准备帧，保留观察起点。总覆盖率达到 100% 仍需要检查等待、重试或遮挡时是否沿用了错误目标。

**如何训练。** 在「接入训练器」勾选「使用子任务指令」，或使用 [SDK 示例](../sdk/python/README.md#使用子任务和算子结果)。默认只用总任务。开启后，首条指令前只用总任务，之后沿用最近生效的指令，直至下一条指令或示范结束。动作区间结束不清空指令。训练样本的 `instruction` 用换行连接总任务和当前步骤，排除动作描述、质检结论和未来步骤。历史与预测窗口均受边界限制。对补齐步必须屏蔽损失。

**预测子任务。** 在发布页展开「LeRobot Recipe · 子任务预测」。[SDK 示例](../sdk/python/README.md#用-lerobot-recipe-预测子任务)通过官方渲染器生成用户总任务与助手目标，只监督当前子任务文本。首条指令前跳过该文本样本。数值动作可由训练器另行读取。

**语言和评分。** 按[官方标注器](https://github.com/huggingface/lerobot/blob/v0.7.1/src/lerobot/annotations/steerable_pipeline/writer.py)的写法，同一示范的每帧保存相同的 `language_persistent` 完整列表。子任务使用 `style="subtask"` 和首个生效帧的时间戳。`task_index` 保留总任务，`action` 保留控制命令。单帧事件保留在 `language_events`，稀疏评分按入选帧重排索引。只读总任务的训练器需要显式使用组合指令和窗口掩码。

## 如何读质量报告

完整性满分 100。每项按覆盖的唯一示范数除以总数，再乘 20。五项分别是相机、状态、真实控制动作、有效标注和动作时间线。预检基于元数据和标注，运行时 SDK 再检查实际轨迹和所读画面。录制包含视频、状态和动作但缺少标注和时间线时得 60 分。

`quality.frames` 和 `quality.subtask_frames` 分别统计去重后的总帧数和主轨子任务命中帧数，包含训练和验证划分。`quality.review_required` 统计任一选中来源报告异常的唯一示范。复核提示不自动删样，未提示也可能是没有跑质检。质检、预检和深度产物清单不计入标注覆盖分。

标注置信度仅使用字段或语义为 `training_confidence` 的 0 至 1 样本级数值。每条示范取最低有效值，在已评测示范中求均值并显示覆盖数。无有效评测时显示未评测。两项指标都不能推断机器人任务成功率。

## 接入方式

| 选择             | 默认行为                                               | 需自行提供或核对                                         |
| ---------------- | ------------------------------------------------------ | -------------------------------------------------------- |
| 通用 Python      | 逐帧读取或连续动作窗口，附 PyTorch 组批与一次更新示例  | 自定义训练器和硬件适配的 torch                           |
| π0.7             | 整理多机位图像、语言提示、关节状态、动作块和有效步掩码 | 具体训练器、权重、机位与编码规则。仅验证 PI-LAS 数据准备 |
| 灵波 LingBot-VLA | 按 SO-101 双机位、手臂五轴和夹爪一轴映射，可选完整转换 | 核对相机含义、绝对位置、单位、归一化和训练器配置         |

参考 [π0.7 研究说明](https://www.pi.website/blog/pi07)、[OpenPI](https://github.com/Physical-Intelligence/openpi) 和[灵波机器人配置](https://github.com/Robbyant/lingbot-vla/blob/main/lingbotvla/data/vla_data/README.md)。模板提供输入示例，平台不调度模型训练。

## 大数据边界

训练机先拿清单，再读取命中的来源索引和数据分片。控制台不提供整库 ZIP。多机按 rank 分配示范。建议按采集批次分目录并顺序读取相邻帧。当前发布最多 64 个登记，原始目录沿用 5,000 个对象和每个 V3 根 20,000 条示范的限制。单个响应上限 128 MiB，包括索引。超大标注应拆批。10 TiB 逻辑清单测试仅覆盖延迟加载和分配，没有测量同等规模的实际吞吐。

## 训练数据 REST API

[开发者接入](../prd/developer.md) · [Python SDK](../sdk/python/README.md)

在「发布训练 → 调用数据集」复制发布编号。以下请求共用 `PILAS_BASE_URL`、`PILAS_API_KEY` 和发布编号 `PILAS_PLAN`，按顺序在同一终端运行。所有 GET 请求都不带正文。成功响应的 `Content-Type` 为 `application/octet-stream`，根据资源类型解码。错误响应见[错误处理](../prd/developer.md#errors)。

<a id="manifest"></a>

### 获取发布清单

`GET /v1/training/{plan_id}/manifest`

**Request**

```sh
ROOT="$PILAS_BASE_URL/v1/training/$PILAS_PLAN"
curl --fail -sS -H "Authorization: Bearer $PILAS_API_KEY" \
  "$ROOT/manifest" -o plan.json
```

**Response · 200 OK**。JSON 节选如下。`version` 表示清单格式版本，`revision` 标识本次发布内容。`train`、`validation` 和 `excluded` 存放来源内从零开始的示范位置。可选的 `sources[].export_issues` 列出该来源无法导出标准目录的原因，例如 `["未声明机型", "缺少控制动作"]`。可继续用通用 Python 逐帧读取。未列出问题只表示元数据检查通过，导出时仍需核对轨迹和视频。

```json
{
  "plan_id": "train_0123456789abcdef0123456789abcdef",
  "version": 2,
  "template": "python",
  "horizon": 16,
  "sources": [{
    "alias": "set-01",
    "lengths": [240, 180],
    "train": [0],
    "validation": [1],
    "excluded": []
  }]
}
```

如果同一示范在多个来源中有不同主轨，`timeline_conflicts` 给出样本编号及各来源的示范位置、动作段数和清空状态，`timeline_choices` 用样本编号映射到发布人确认的来源别名。同一工作台的有效 Key 可读取各发布版本。删除某个发布编号不影响其他版本。

<a id="shards"></a>

### 获取来源索引

`GET /v1/training/{plan_id}/{alias}/index`

**Request**。从清单选择包含训练示范的来源，保留第一条训练示范的位置。

```sh
ALIAS=$(jq -er 'first(.sources[] | select(.train | length > 0) | .alias)' plan.json)
POS=$(jq -er --arg a "$ALIAS" '.sources[] | select(.alias == $a) | .train[0]' plan.json)
curl --fail -sS -H "Authorization: Bearer $PILAS_API_KEY" \
  "$ROOT/$ALIAS/index" -o index.json
```

**Response · 200 OK**。JSON 的 `episodes` 数组与清单中该来源的 `lengths` 一一对应。下面节选一条示范，分片编号仅作示意，调用时直接使用响应中的完整值。

```json
{
  "episodes": [{
    "offset": 0,
    "info": "a3b1…",
    "tasks": "35e6…",
    "data": "79bd…",
    "videos": {"front": "26de…", "wrist": "1fe4…"},
    "scores": {"demo": "5d4e…"},
    "sample": {"episode": {"episode_index": 0, "length": 240}}
  }]
}
```

`info` 指向描述文件，`tasks` 指向指令表，`data` 指向轨迹，`videos` 按机位索引视频。可选的 `scores` 按名称索引逐帧评分表，示范机位的 `depth_unit` 和来源特征的 `depth_units` 标明深度单位。`offset` 指示示范在轨迹中的起点。`sample` 包含示范和标注，`timeline_source` 是提供主轨的来源别名（无轨时省略），`review_required` 提示是否需复核，`supplements` 可包含其他来源的补充标注。

### 获取数据分片

`GET /v1/training/{plan_id}/{alias}/{part}`

**Request**。以下命令只读取目标示范所在的轨迹分片。`part` 为索引提供的完整分片编号。

```sh
PART=$(jq -er --argjson i "$POS" '.episodes[$i].data' index.json)
curl --fail -sS -H "Authorization: Bearer $PILAS_API_KEY" \
  "$ROOT/$ALIAS/$PART" -D shard.headers -o trajectory.parquet
```

**Response · 200 OK**。正文是原始文件字节。`ETag` 是带引号的完整内容摘要，`X-Content-SHA256` 为完整文件的 SHA-256 十六进制值。下载后核对完整文件再使用。

续传时发送 `Range: bytes=4096-` ，并将首次响应中带引号的 `ETag` 原样填入 `If-Range`。仅在 `206 Partial Content` 且 `Content-Range` 起点匹配时追加到已有 4096 字节。收到 `200` 时使用整个响应替换本地副本。`416` 表示请求范围不可用，需重新核对偏移量。

<a id="kit"></a>

### 下载接入示例

`GET /v1/training/{plan_id}/kit`

**Request**

```sh
curl --fail -sS -H "Authorization: Bearer $PILAS_API_KEY" \
  "$ROOT/kit" -o pilas-examples.zip
```

**Response · 200 OK**。ZIP 包含 `plan.json`、`README.md`、`check_data.py` 和 `pytorch.py`。选择对应模板时还包含 `pi07.py` 或 `lingbot.py`。压缩包不含原始数据和 Key。
