# 在训练机上使用已发布的数据

设置 PILAS_BASE_URL，并通过训练机的密钥管理注入 PILAS_API_KEY。当前工作台任一有效 API Key 均可读取此版本。在当前目录运行 `python check_data.py` 试读两组示范。保留 plan.json 核对版本。

- 通用 Python 可用 `connect().episodes("train")` 逐条读取，缺少真实动作时只读帧。有状态、动作和一致机位时可另装 torch，运行 `python pytorch.py` 完成一次小型线性层更新。将 Demonstrations 交给自己的 DataLoader 时，按实际进程传入 rank 和 world_size。
- π0.7 选择 `python pi07.py`。将 `map(pi07_input, connect().windows())` 交给训练器的预处理层。输入是 PI-LAS 中间字段，需自行对接具体训练器的图像键名、指令分词、状态及动作归一化和有效步掩码。未包含官方训练器或模型权重。
- 灵波选择 `python lingbot.py`。使用 `map(lingbot_input, connect().windows())` 按需读取。示例把前置和腕部机位映射到 camera_top 和 camera_wrist_left，五轴手臂和一轴夹爪使用绝对位置。核对物理机位和量纲后，在训练器数据配置中匹配相机和关节维度。仅在训练器要求本地目录时使用 `python lingbot.py --convert`，需要 pandas、PyAV 的 libx264 和完整输出空间。以生成的 pilas_so101.yaml 配置机器人，归一化只统计 train，validation 留作验证。

可给上述三个训练示例加 `--use-subtasks`，例如 `python pytorch.py --use-subtasks`。总任务和当前步骤用换行拼接，未标帧只用总任务。动作在步骤边界补零，训练时使用有效步掩码。导出与训练开关分开，`--convert` 不同时接受该参数。通过 `episode.review_required` 筛查质检告警，`episode.interactions(t)` 读取当前帧交互物品。

通用导出可在当前目录使用以下 Python 代码。

```python
from check_data import connect

connect().export_lerobot("pilas-data")
```

不同结构独立生成目录，读取训练窗口时用 `group=1` 指定分组，PyTorch 示例默认试读第 1 组。

示例检查数据通路。完整 VLA 微调需另备训练器和权重。多进程示范长度可能不同，使用同步梯度时请对齐各进程训练步数。
