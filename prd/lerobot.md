# LeRobotDataset v3.0 数据格式

本文采用 [LeRobot 官方文档](https://huggingface.co/docs/lerobot/index)中的 [v3.0 Parquet 与 MP4 目录布局](https://huggingface.co/docs/lerobot/lerobot-dataset-v3)。**`meta/` 描述数据和索引，`data/` 每帧一行，`videos/` 每路相机单独存视频**。采集、工作流、编辑和训练使用同一套帧索引与特征定义。

本文展示**可直接交给 LeRobot 读取的完整目录**。七牛托管时，平台把视频放在 `input/raw/`，录制文件放在 `input/record/`，工作流和训练版本通过清单引用原件。已有 LeRobot 根保留原位置。两种存放方式如何对应，见[七牛云上的 LeRobot 数据集](qiniu_lerobot.md)。

一次连续示范称为一个 Episode。下文用 LeRobot 0.7.1 写出的合成数据举例。两条示范各长 2 秒，每秒 4 帧，共 16 帧。

## 数据集目录

```text
<root>/
├── meta/
│   ├── info.json                    数据集规模、特征定义、文件路径模板
│   ├── tasks.parquet                总任务文本与编号的对应表
│   ├── stats.json                   整个数据集的特征统计
│   └── episodes/
│       └── chunk-000/file-000.parquet   每条示范一行，记录帧范围和视频位置
├── data/
│   └── chunk-000/file-000.parquet       每帧一行，记录状态、动作、时间和语言标注（可选）
├── videos/                              使用视频特征时存在
│   ├── observation.images.front/chunk-000/file-000.mp4         RGB 画面
│   └── observation.images.front_depth/chunk-000/file-000.mp4   深度图
└── scores/                              有逐帧评分时存在
    └── demo.parquet                     名为 demo 的评分表
```

`<root>` 是一个数据集的根目录。`chunk-000` 是第一组文件，`file-000` 是组内第一个分片。**一个文件可以存多条示范。** 本例的两条示范共用一个帧表和两路 MP4。示范索引、帧表和各路视频可以独立分片，查找文件时要读 `meta/episodes/` 中的编号，不能用示范号拼文件名。

## `meta/info.json` 定义了哪些数据

以下保留示例的全部特征和路径模板，省略工具声明和部分视频编码参数。`v3.0` 是数据格式版本，`0.7.1` 是生成示例的 Python 包版本。

```json
{
  "codebase_version": "v3.0",
  "robot_type": "synthetic_gripper",
  "fps": 4,
  "total_episodes": 2,
  "total_frames": 16,
  "total_tasks": 2,
  "splits": {"train": "0:2"},
  "chunks_size": 1000,
  "data_files_size_in_mb": 100,
  "video_files_size_in_mb": 200,
  "data_path": "data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet",
  "video_path": "videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4",
  "features": {
    "timestamp": {"dtype": "float32", "shape": [1], "names": null},
    "frame_index": {"dtype": "int64", "shape": [1], "names": null},
    "episode_index": {"dtype": "int64", "shape": [1], "names": null},
    "index": {"dtype": "int64", "shape": [1], "names": null},
    "task_index": {"dtype": "int64", "shape": [1], "names": null},
    "observation.state": {"dtype": "float32", "shape": [2], "names": ["x", "opening"]},
    "action": {"dtype": "float32", "shape": [2], "names": ["x", "opening"]},
    "observation.images.front": {
      "dtype": "video", "shape": [64, 64, 3], "names": ["height", "width", "channels"],
      "info": {"is_depth_map": false, "video.fps": 4, "video.codec": "h264"}
    },
    "observation.images.front_depth": {
      "dtype": "video", "shape": [64, 64, 1], "names": ["height", "width", "channels"],
      "info": {
        "is_depth_map": true, "depth_unit": "mm",
        "video.fps": 4, "video.codec": "hevc", "video.pix_fmt": "gray12le",
        "video.depth_min": 0.01, "video.depth_max": 10.0,
        "video.shift": 3.5, "video.use_log": true
      }
    },
    "language_persistent": {"dtype": "language", "shape": [1], "names": null},
    "language_events": {"dtype": "language", "shape": [1], "names": null}
  }
}
```

| 字段 | 怎么读 |
| --- | --- |
| `splits.train` | `"0:2"` 按示范划分，包含示范 0 和 1，右端 2 不包含在内。 |
| `chunks_size`、`*_files_size_in_mb` | 每组最多容纳的分片数，以及数据和视频各自的目标文件大小（MB）。 |
| `data_path`、`video_path` | 相对根目录的路径模板。`:03d` 将编号补足三位，`video_key` 使用完整特征名，如 `observation.images.front`。 |
| `features` | 每个特征的 `dtype` 表示类型，`shape` 表示单帧形状，`names` 说明各维或各轴的含义。本例状态和动作的第一个数是位置，第二个数是夹爪开度。 |

相机名、控制轴、分辨率和编码参数由具体数据集决定。语言、深度和评分均可选。只有 `dtype="video"` 的特征需要通过视频路径取画面，`dtype="image"` 的图像随帧存入 Parquet。

## `meta/episodes/` 定位一条示范

索引表每行对应一条示范。下表把各路视频的起止时间合并成区间。所有区间都包含起点、排除终点。

| `episode_index` | `tasks` | `length` | `dataset_from_index` | `dataset_to_index` | RGB（秒） | 深度（秒） |
| --- | --- | ---: | ---: | ---: | --- | --- |
| 0 | `["把红块移到右侧"]` | 8 | 0 | 8 | [0, 2) | [0, 2) |
| 1 | `["把蓝块移到左侧"]` | 8 | 8 | 16 | [2, 4) | [2, 4) |

- **全局帧号**从 0 连续编号，示范内帧号每次从 0 重新开始。两者的关系是 `index = dataset_from_index + frame_index`。
- **帧表**用 `data/chunk_index` 和 `data/file_index` 填入 `data_path`。本例两行的这两个值都是 0，示范 1 占同一文件中的全局帧 8 到 15。
- **视频**按每个特征分别读取 `videos/<video_key>/chunk_index` 和 `videos/<video_key>/file_index`，填入 `video_path`。同一前缀下的 `from_timestamp` 和 `to_timestamp` 给出该示范在这个 MP4 内的时间范围。这里带斜杠的名称都是索引表的列名。

## `data/` 的一帧如何关联总任务和子任务

### 总任务查 `meta/tasks.parquet`

| `task_index` | `task`（文本索引） |
| ---: | --- |
| 0 | 把红块移到右侧 |
| 1 | 把蓝块移到左侧 |

帧表用 `task_index` 引用总任务。多条示范可以复用同一个任务编号。示范 0 的夹爪依次靠近、夹取、移动，整个过程的 `task_index` 都是 0。

### 子任务存在哪里

**每帧的 `language_persistent` 单元格存一个列表。示范 0 的 8 行都存有相同的三条子任务。** 下面把 `data/chunk-000/file-000.parquet` 中全局帧 4 的一行转成 JSON 展示。为突出子任务，只省略该帧的 `language_events` 问答列。

```json
{
  "index": 4,
  "episode_index": 0,
  "frame_index": 4,
  "timestamp": 1.0,
  "task_index": 0,
  "observation.state": [0.25, 0.25],
  "action": [0.3125, 0.125],
  "language_persistent": [
    {
      "role": "assistant", "style": "subtask", "timestamp": 0.0,
      "content": "靠近红块", "camera": null, "tool_calls": null
    },
    {
      "role": "assistant", "style": "subtask", "timestamp": 0.75,
      "content": "闭合夹爪，夹稳红块", "camera": null, "tool_calls": null
    },
    {
      "role": "assistant", "style": "subtask", "timestamp": 1.5,
      "content": "向右移动红块", "camera": null, "tool_calls": null
    }
  ]
}
```

帧的 `timestamp` 是距示范开始的秒数。列表中每条 `timestamp` 是这条指令开始生效的秒数。按[官方语言列规则](https://huggingface.co/docs/lerobot/language_and_recipes)，在 `style="subtask"` 的记录中，选起点不晚于当前帧且最接近当前帧的一条。最后一条持续到示范结束。

| 示范内帧号 `frame_index` | 时间（秒） | 当前子任务 |
| --- | --- | --- |
| 0、1、2 | [0, 0.75) | 靠近红块 |
| 3、**4**、5 | [0.75, 1.50) | **闭合夹爪，夹稳红块** |
| 6、7 | [1.50, 2) | 向右移动红块 |

在 PI-LAS 的 `pi_las/action_segments` 扩展中，`start`、`end` 只界定观察区间。比如以 4 fps 录制，夹爪在 0.75 秒开始闭合，0.50 秒已能确定夹取目标，可以保留 `start=0.75`，另设 `subtask_start=0.50`。此时官方语言列以帧号 2 的原始时间戳为起点。省略 `subtask_start` 时按动作起点定位。官方读取器只依赖持续语言列。

帧号 4 对应 1.00 秒，读到第二条指令。[修改这条指令后](qiniu_lerobot.md#改一句子任务会写入什么)，已发布版本仍可读取原文。同一行的 `observation.state` 是实测状态，`action` 是控制命令。只发生在这一帧的问答放在 [`language_events`](https://huggingface.co/docs/lerobot/annotation_pipeline) 中。示范 1 没有语言标注，两列都是空列表。

## `videos/` 如何找到同一帧的 RGB 和深度图

帧表的 `timestamp` 在每条示范开始时从 0 计时。**视频内时间 = 该路视频的 `from_timestamp` + 帧的 `timestamp`**。每路视频分别查自己的起点，本例两路的起点恰好相同。

| `episode_index` | 示范内 `frame_index` | 全局 `index` | 帧时间 | RGB 文件内时间 | 深度文件内时间 |
| ---: | ---: | ---: | ---: | --- | --- |
| 0 | 4 | 4 | 1 秒 | 0 + 1 = 1 秒 | 0 + 1 = 1 秒 |
| 1 | 4 | 12 | 1 秒 | 2 + 1 = 3 秒 | 2 + 1 = 3 秒 |

本例的 `front` 存三通道彩色画面，`front_depth` 存单通道深度。读取时看[特征的 `info.is_depth_map` 标记](https://github.com/huggingface/lerobot/blob/v0.7.1/src/lerobot/datasets/feature_utils.py)，机位名后缀仅用于命名。`depth_unit="mm"` 表示深度单位为毫米。还原物理距离时需要使用[深度解码参数](https://github.com/huggingface/lerobot/blob/v0.7.1/src/lerobot/datasets/depth_utils.py)，不能把视频灰度值直接当成毫米数。

## 统计与逐帧评分

- **`meta/stats.json`** 按特征保存全数据集的统计量，如最小值、最大值、均值和标准差。本例 `action` 的 `count` 为 `[16]`，`mean` 为 `[0.0, 0.234375]`，依次对应 `x` 和 `opening`。单条示范的统计在示范索引的 `stats/<特征名>/<统计量>` 列中。
- **[`scores/<name>.parquet`](https://huggingface.co/docs/lerobot/reward_scoring)** 可选。用 `(episode_index, frame_index)` 关联原帧，`index` 保留全局帧号。本例 `demo.parquet` 只有两行，全局帧 4 和 12 的 `quality` 分别为 0.875 和 0.625。`demo` 和 `quality` 都由示例命名。
