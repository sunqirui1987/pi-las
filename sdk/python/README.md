# PI-LAS Dataset SDK 0.3.0

Python 3.10 及以上。直接访问工作台或本地 LeRobot V3 目录，无需第三方数据平台。训练由自己的机器运行。首次使用建议从工作台「发布训练 → 发布记录 → 调用数据集」复制包含真实发布编号的 Python 代码。「调用示例」可试读首条数据，「接入训练器」提供对应模型的 DataLoader 和字段映射。

## 1. 安装和试读

在训练机执行。远程访问需将下方地址改为训练机能访问的工作台 HTTPS 根地址。将 PILAS_PLAN 替换为本次发布编号。

```bash
export PILAS_BASE_URL="http://127.0.0.1:3000"
export PILAS_PLAN="train_替换成你的发布编号"
python -m pip install "pilas-dataset[video] @ ${PILAS_BASE_URL}/sdk/pilas_dataset-0.3.0-py3-none-any.whl"
python -m pilas_dataset --url "$PILAS_BASE_URL" --plan "$PILAS_PLAN" --cache-gib 4
```

在工作台「通用 → API Keys」创建 Key，创建人和平台管理员可随时查看和复制完整值。在发布版本的调用页关联同一 Key。有权查看时，页面示例默认填入完整值，分享或提交代码前请点击「改用环境变量」。训练机设置 PILAS_API_KEY，或在命令行试读时按提示输入。换绑、解除关联、删除发布或管理员撤销 Key 后，后续请求无法通过原授权。已缓存数据不会被远程删除。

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
| `episode.label.get("supplements", [])` | 查看同一条录制其他版本的标注。动作时间线按选择顺序取首个非空版本                   |
| `episode.trajectory()`                 | 返回只读的状态、动作、任务编号。动作时间线不能替代控制动作                         |
| `plan.windows(history=1, stride=1)`    | 观察历史包含当前帧，默认动作步数取清单值，从当前帧开始且不跨任务或示范             |
| `images`、`state`、`actions`           | 单机位形状为历史长度 × 高 × 宽 × RGB，状态为历史长度 × 轴数，动作为预测步数 × 轴数 |
| `tail="pad"`、`valid`                  | 尾部补零时使用有效步掩码过滤损失。默认 drop 丢弃短窗口                             |
| `collate_samples`                      | 可选 PyTorch 批处理函数，要求机位和各张量尺寸一致                                  |

## 3. 获取与版本对应的示例

```bash
python -m pilas_dataset --url "$PILAS_BASE_URL" --plan "$PILAS_PLAN" --examples pilas-example
cd pilas-example
python check_data.py
```

示例目录必须是新目录。仅保存清单和脚本。检查脚本后自行运行。

- 通用 Python 可另装与训练机匹配的 PyTorch，执行 `python pytorch.py`，使用真实批次做一次线性层更新。示例中的 Demonstrations 按训练进程和 DataLoader 工作进程分配示范。同步训练须自行对齐步数。
- π0.7 执行 `python pi07.py`，用 `map(pi07_input, plan.windows())` 获取图像、指令、状态、动作和有效步掩码。输出为 PI-LAS 的中间字段。需要自行接入训练器的图像变换、语言分词、动作归一化与损失，未验证官方微调。
- 灵波执行 `python lingbot.py`，用 `map(lingbot_input, plan.windows())` 读取 SO-101 前置和腕部相机、五轴机械臂和一轴夹爪。请核实绝对位置、单位和[训练器映射](https://github.com/Robbyant/lingbot-vla/blob/main/lingbotvla/data/vla_data/README.md)。如需本地数据目录才运行 `python lingbot.py --convert`。转换用 pandas 和支持 libx264 的 PyAV，要求单条示范内单指令，会重编码全部数据并占用相应磁盘。输出训练根、可选验证根与机器人配置。未运行完整 VLA 训练。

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

401 检查 API Key 是否有效。404 检查发布编号及其关联的 Key。403 检查账号和读取授权。409 表示源版本发生变化，回到工作台重新预检。SDK 校验失败时请检查代理有无截断响应或改写摘要。没有完整窗口时可减小动作步数或按掩码补齐。详见[发布与去重规则](../../prd/vla-training-review.md)。

## 维护

在仓库根运行 `make training-sdk` 构建 wheel。安装 wheel、pytest、torch、pandas 和视频依赖后运行 `make test-training-sdk`。需要本地 PILAS_TEST_DATABASE_URL 和 test_data 的 SO-101 实录，使用独立 PostgreSQL schema、模拟对象存储和真实 HTTP 路由。10 TiB 测试使用模拟清单。
