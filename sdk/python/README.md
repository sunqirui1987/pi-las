# PI-LAS Dataset SDK 0.7.0

Python 3.10 及以上。直接访问工作台或本地 LeRobot V3 目录，无需第三方数据平台。训练由自己的机器运行。首次使用建议从工作台「发布训练 → 发布记录 → 调用数据集」复制包含真实发布编号的 Python 代码。「调用示例」可试读首条数据，「接入训练器」提供对应模型的 DataLoader 和字段映射。

## 1. 安装和试读

在训练机执行。远程访问需将下方地址改为训练机能访问的工作台 HTTPS 根地址。将 PILAS_PLAN 替换为本次发布编号。

```bash
export PILAS_BASE_URL="http://127.0.0.1:3000"
export PILAS_PLAN="train_替换成你的发布编号"
python -m pip install "pilas-dataset[video] @ ${PILAS_BASE_URL}/sdk/pilas_dataset-0.7.0-py3-none-any.whl"
python -m pilas_dataset --url "$PILAS_BASE_URL" --plan "$PILAS_PLAN" --cache-gib 4
```

平台管理员可在工作台「通用 → API Keys」创建 Key 并设置有效期。工作台成员均可查看和复制完整 Key。将工作台任一有效 Key 注入训练机的 `PILAS_API_KEY`，或在命令行试读时按提示输入。发布版本无需绑定 Key。SDK 0.7.0 支持新的短 Key 和有效期内的客户 JWT。Key 到期或被撤销后，可改用另一把有效 Key。删除发布后不能继续取数，已缓存数据不会被远程删除。

## 2. 在自己的训练代码中读取

生产训练通过密钥管理注入 PILAS_API_KEY。交互式调试也可以向 StreamingPlan 传入 `api_key=getpass.getpass()`。初始化时只获取清单。

```python
import os
from pilas_dataset import StreamingPlan

plan = StreamingPlan(
    os.environ["PILAS_BASE_URL"],
    os.environ["PILAS_PLAN"],
    cache="~/.cache/pi-las",
    cache_bytes=4 << 30,
)
print(plan.manifest["revision"], plan.manifest["quality"])
episode = next(plan.episodes("train"))
frame = episode.frame(0, cameras=[])
print(episode.length, frame.timestamp)
```

有真实状态和动作的录制可生成训练窗口。仅用训练集拟合归一化统计。验证集可能为空。

```python
from pilas_dataset import lingbot_input, pi07_input

samples = plan.windows(
    split="train",
    rank=int(os.getenv("RANK", "0")),
    world_size=int(os.getenv("WORLD_SIZE", "1")),
    tail="pad",
)
sample = next(samples)
print(sample.state.shape, sample.actions.shape, sample.valid.sum())
if plan.manifest["template"] == "pi07":
    print(pi07_input(sample).keys())
elif plan.manifest["template"] == "lingbot":
    print(lingbot_input(sample).keys())
```

| 接口                                   | 用法                                                                               |
| -------------------------------------- | ---------------------------------------------------------------------------------- |
| `plan.episodes("validation")`          | 仅取完整验证示范，训练集与验证集互斥                                               |
| `episode.frame(t, cameras=["front"])`  | 零基帧号。空机位列表跳过视频，省略读取全部。缺失的动作或状态为 None                |
| `episode.label.get("supplements", [])` | 查看同一条录制其他版本的标注。主轨冲突由发布人明确选择，清空不会恢复旧指令                   |
| `episode.trajectory()`                 | 返回只读的状态、动作、任务编号。动作时间线不能替代控制动作                         |
| `plan.windows(history=1, stride=1)`    | 观察历史包含当前帧，默认动作步数取清单值，从当前帧开始且不跨任务或示范             |
| `images`、`state`、`actions`           | 单机位形状为历史长度 × 高 × 宽 × RGB，状态为历史长度 × 轴数，动作为预测步数 × 轴数 |
| `tail="pad"`、`valid`                  | 尾部补零时使用有效步掩码过滤损失。默认 drop 丢弃短窗口                             |
| `collate_samples`                      | 可选 PyTorch 批处理函数，要求机位和各张量尺寸一致                                  |

## 使用子任务和算子结果

对同一个发布编号，默认使用总任务。打开子任务后，`sample.task` 和 `sample.subtask` 分别是原指令和当前步骤，`sample.instruction` 是传给分词器的组合文本。没有步骤时只用总任务。动作观察区间包含起点、排除终点。可选的 `subtask_start` 可以早于 `start`，最早为上一动作结束时，首段最早为 0。省略时跟随 `start`。子任务持续到下一条指令或示范结束。普通动作说明不会自动变成指令。

```python
options = dict(group=1, horizon=16, use_subtasks=True, tail="pad")
counts = plan.window_counts(**options)
if not counts["available"]:
    raise ValueError("没有可用窗口，请检查分组和动作步数")
sample = next(plan.windows(**options))
instruction = sample.instruction
targets = sample.actions[sample.valid]
```

用 `valid` 屏蔽补齐步的损失。训练器不支持掩码时用 `tail="drop"`，以 `counts["dropped"]` 查看因尾部不足丢弃的窗口数。本地 `Dataset.windows` 也支持 `use_subtasks`，读取单组目录时省略 `group`。命令行加 `--use-subtasks --group 1 --tail pad` 可只核对窗口数量。

```python
for episode in plan.episodes("train", group=1):
    if episode.review_required:
        continue
    objects = list(episode.interactions(0, include_supplements=True))
    reports = episode.operator_outputs("las_embodied_precheck", include_supplements=True)
```

这里显式跳过待复核示范，默认加载器保留所有入选数据。`episode.timeline_source` 标明生效时间线的来源，`operator_outputs` 默认只查当前来源。查看[六个算子的训练用途和导出边界](../../docs/training.md#算子如何参与训练)。

## 用 LeRobot Recipe 预测子任务

在训练环境安装 `python -m pip install "lerobot[dataset]==0.7.1" PyYAML`。SDK 随包提供 [subtask.yaml](src/pilas_dataset/subtask.yaml)，使用 [LeRobot 官方 Recipe](https://huggingface.co/docs/lerobot/language_and_recipes) 的 `${task}` 和 `${subtask}` 绑定。下例复用上文的 `plan`，本地打开的 Episode 也可直接调用。

```python
for episode in plan.episodes("train"):
    for t in range(episode.length):
        rendered = episode.render_subtask(t)
        if rendered is None:
            continue
        print(rendered["message_streams"], rendered["target_message_indices"])
        break
```

`render_subtask(t)` 接收示范内零基帧号，按该帧真实时间和当前主轨解析指令。首条指令之前以及清空后返回 `None`。有指令时返回官方渲染结果，总任务在 `high_level`，助手的当前指令在 `low_level`，文本目标索引为 `[1]`。如需动作监督，用同一帧的 `episode.frame(t).action` 或动作窗口。这个方法只构建消息，不执行优化器更新。

## 从发布版本导出 LeRobot V3

七牛 `output/train/` 只保存发布清单，按修订读取共享视频。以下命令在训练机生成独立目录，格式可对照 [LeRobotDataset v3.0 数据格式](../../prd/lerobot.md)。

```bash
python -m pilas_dataset --url "$PILAS_BASE_URL" --plan "$PILAS_PLAN" --export-lerobot pilas-data
```

也可以调用 `plan.export_lerobot("pilas-data")`。选择新目录，预留视频重编码和数值统计所需的磁盘。SDK 只写发布清单入选的示范，读回首尾帧通过后才移动到目标目录。[目录和分组规则](../../docs/training.md#按发布版本导出)

- 每个目录保留原始机位和轴序，重建逐帧任务索引和视频时间。状态、动作的 `mean`、`std`、`min`、`max`、`q01`、`q99` 按目录内实际帧计算。训练和验证的归一化均使用训练目录的统计。
- 多组发布用 `plan.windows(group=1)` 或 `plan.episodes("validation", group=1)` 读取指定组。逐条读取可省略组号。组号见版本详情。
- 新采集的含动作录制可从 `frame.source_times_ns` 核对各通道相对时间。没有原始时间列时返回 `None`。导出保留原始时间列。工作流标注、动作段和去重时的补充标注保存在示范索引，使用 `episode.annotations`、`episode.segments` 和 `episode.label["supplements"]` 读取。同一示范每帧保留完整的 `language_persistent` 列表，`frame.subtask` 返回当前指令，`frame.language_events` 返回当前帧事件。评分按选集重排。深度相机按特征声明解码为单通道毫米或米，普通相机返回 RGB。

## 3. 获取与版本对应的示例

```bash
python -m pilas_dataset --url "$PILAS_BASE_URL" --plan "$PILAS_PLAN" --examples pilas-example
cd pilas-example
python check_data.py
```

示例目录必须是新目录。仅保存清单和脚本。检查脚本后自行运行。

- 通用 Python 可另装与训练机匹配的 PyTorch，执行 `python pytorch.py`，使用真实批次做一次线性层更新。示例中的 Demonstrations 按训练进程和 DataLoader 工作进程分配示范。同步训练须自行对齐步数。
- π0.7 执行 `python pi07.py`，用 `map(pi07_input, plan.windows())` 获取图像、指令、状态、动作和有效步掩码。输出为 PI-LAS 的中间字段。需要自行接入训练器的图像变换、语言分词、动作归一化与损失，未验证官方微调。
- 灵波执行 `python lingbot.py`，用 `map(lingbot_input, plan.windows())` 读取 SO-101 前置和腕部相机、五轴机械臂和一轴夹爪。请核实绝对位置、单位和[训练器映射](https://github.com/Robbyant/lingbot-vla/blob/main/lingbotvla/data/vla_data/README.md)。如需本地数据目录才运行 `python lingbot.py --convert`。转换用 pandas 和支持 libx264 的 PyAV，会重编码全部数据并占用相应磁盘。输出训练根、可选验证根与机器人配置。未运行完整 VLA 训练。

## 本地 LeRobot V3

```python
from pilas_dataset import Dataset

with Dataset.open_lerobot("recording") as data:
    print(len(data), list(data.describe()))
    print(data.episode(0).frame(0).instruction)
```

对 PI-LAS 已导出的完整交付目录改用 `Dataset.open_export("export")`，核对完成清单和各来源。无需工作台令牌。

## 大规模使用和排错

按采集批次分目录，建议顺序消费相邻帧。每个进程只打开分配到的来源。命中来源时加载其索引，数据分片按需读取。缓存默认 4 GiB，至少 128 MiB，同目录进程用文件锁协调，按最近访问淘汰。单个响应最多 128 MiB，网络临时失败最多尝试三次，同一次读取中使用 Range 和 If-Range 续传。重启后复用已校验完成的缓存。网关和本地缓存都存在并发限制，批量训练前应以真实视频和设备测量吞吐。

401 检查程序 API Key 是否到期、已撤销或误用了工作台登录令牌。404 检查工作台、发布编号和资源路径。403 检查账号和读取授权。409 表示源版本发生变化，回到工作台重新预检。SDK 校验失败时请检查代理有无截断响应或改写摘要。没有完整窗口时可减小动作步数或按掩码补齐。详见[发布与去重规则](../../docs/training.md)。

## 维护

在仓库根运行 `make training-sdk` 构建 wheel。安装 wheel、pytest、torch、pandas 和视频依赖后运行 `make test-training-sdk`。需要本地 PILAS_TEST_DATABASE_URL 和 test_data 的 SO-101 实录，使用独立 PostgreSQL schema、模拟对象存储和真实 HTTP 路由。10 TiB 测试使用模拟清单。另可设置 `PILAS_TEST_LEROBOT_PYTHON` 指向安装了 lerobot[dataset] 0.7.1 的解释器，离线读取实际导出。已有本地 Jazzy 镜像时，执行 `go test -tags sdkcheck -count=1 ./api/router -run ^TestROSTrainingSDK$` 验证禁网容器中的合成发布与接收。
