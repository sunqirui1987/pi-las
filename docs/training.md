# 发布训练数据

在「发布训练」选择就绪数据集，选接入方式，完成预检。发布后自动进入调用页，已发布的版本从「发布记录 → 调用数据集」进入同一页面。接入指南按模型筛选可用版本，另提供本地读取示例。从「通用 → API Keys」创建 Key，在调用页关联并通过 `PILAS_API_KEY` 注入训练机。训练机用[Python SDK](../sdk/python/README.md)拉取固定版本中实际需要的分片。使用已有本地 LeRobot V3 目录时可直接读取。

## 重复的录制如何处理

例如同一批 8 条录制和两个各含 8 条的标注结果，全部选中后显示 24 条输入、16 条副本、8 条唯一示范。确认去重仅影响当前发布。部分重叠时保留每个来源独有的示范。

- 以平台原始录制身份和示范编号识别重复，同一身份修订不一致则停止。同一视频复制到不同物理目录不会通过画面相似度自动合并。
- 按选择顺序保留第一次出现的轨迹，动作时间线取第一个非空版本。其他来源的标注与时间线保留在 SDK 的 `episode.label["supplements"]` 中。
- 每个来源在去重后按完整示范从末尾划出验证集，四舍五入。正比例且至少两条时最少留一条，只有一条时全部训练。不同任务之间不跨界拼接动作窗口。
- 版本摘要覆盖来源顺序、录制和标注修订、参数、划分与质量。重新发布产生新记录。源被撤权、删除或修订变化时读取会停止。需长期复现时，应另外保留源对象版本和训练环境。

## 如何读质量报告

完整性满分 100。每项按覆盖的唯一示范数除以总数，再乘 20。五项分别是相机、状态、真实控制动作、有效标注和动作时间线。预检基于元数据和标注，运行时 SDK 再检查实际轨迹和所读画面。录制包含视频、状态和动作但缺少标注和时间线时得 60 分。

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

在「发布训练 → 调用数据集」关联工作台 Key。以下请求共用 `PILAS_BASE_URL`、`PILAS_API_KEY` 和发布编号 `PILAS_PLAN`，按顺序在同一终端运行。所有 GET 请求都不带正文。成功响应的 `Content-Type` 为 `application/octet-stream`，根据资源类型解码。错误响应见[错误处理](../prd/developer.md#errors)。

<a id="manifest"></a>

### 获取发布清单

`GET /v1/training/{plan_id}/manifest`

**Request**

```sh
ROOT="$PILAS_BASE_URL/v1/training/$PILAS_PLAN"
curl --fail -sS -H "Authorization: Bearer $PILAS_API_KEY" \
  "$ROOT/manifest" -o plan.json
```

**Response · 200 OK**。JSON 节选如下。`version` 表示清单格式版本，`revision` 标识本次发布内容。`train`、`validation` 和 `excluded` 存放来源内从零开始的示范位置。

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
    "sample": {"episode": {"episode_index": 0, "length": 240}}
  }]
}
```

`info` 指向描述文件，`tasks` 指向指令表，`data` 指向轨迹，`videos` 按机位索引视频。`offset` 指示示范在轨迹中的起点。`sample` 包含示范和标注，`supplements` 可包含其他来源的补充标注。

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
