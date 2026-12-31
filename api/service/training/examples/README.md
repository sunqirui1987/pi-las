# 在训练机上使用已发布的数据

设置 PILAS_BASE_URL，并通过训练机的密钥管理注入 PILAS_API_KEY。在工作台为当前版本关联同一个 API Key。在当前目录运行 `python check_data.py` 试读两组示范。保留 plan.json 核对版本。

- 通用 Python 可用 `connect().episodes("train")` 逐条读取，缺少真实动作时只读帧。有状态、动作和一致机位时可另装 torch，运行 `python pytorch.py` 完成一次小型线性层更新。将 Demonstrations 交给自己的 DataLoader 时，按实际进程传入 rank 和 world_size。
- π0.7 选择 `python pi07.py`。将 `map(pi07_input, connect().windows())` 交给训练器的预处理层。输入是 PI-LAS 中间字段，需自行对接具体训练器的图像键名、指令分词、状态及动作归一化和有效步掩码。未包含官方训练器或模型权重。
- 灵波选择 `python lingbot.py`。使用 `map(lingbot_input, connect().windows())` 按需读取。示例把前置和腕部机位映射到 camera_top 和 camera_wrist_left，五轴手臂和一轴夹爪使用绝对位置。核对物理机位和量纲后，在训练器数据配置中匹配相机和关节维度。仅在训练器要求本地目录时使用 `python lingbot.py --convert`，需要 pandas、PyAV 的 libx264 和完整输出空间。转换仅支持单条示范内单指令。以生成的 pilas_so101.yaml 配置机器人，归一化只统计 train，validation 留作验证。

示例检查数据通路。完整 VLA 微调需另备训练器和权重。多进程示范长度可能不同，使用同步梯度时请对齐各进程训练步数。
