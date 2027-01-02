<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">开源具身智能数据管线 · Robotics Data Pipeline</h2>

<p align="center">
  接入机器人多机位视频、关节状态和控制指令，在自托管工作台批量标注、逐帧校对。<br>
  将结果导出为 LeRobot V3，或发布固定版本供训练机通过 Python 读取。
</p>

<p align="center">
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="#本地试读">本地试读</a> ·
  <a href="docs/guide.md">使用指南</a> ·
  <a href="sdk/python/README.md">Python SDK</a> ·
  <a href="README.en.md">English</a>
</p>

[![SO-101 将蓝色方块放入盒中，前置与腕部相机、动作标注和夹爪位置曲线同步回放](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

## 快速开始

准备一个七牛 Kodo 空间和一份 LeRobot V3 录制。手边没有录制时，可用[公开 SO-101 样例](#本地试读)中的短片目录跑通以下流程。前三步无需配置模型。

### 1. 安装并登录

在 Linux AMD64 主机上安装 Docker、Docker Compose v2.30+、Bash 和 wget，然后执行以下命令。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

按提示创建管理员，打开 [PI-LAS 工作台](http://127.0.0.1:13000/login)。在远程服务器安装时，可通过 SSH 转发访问。本机已有源码也可用 Docker Compose 启动。详见[部署手册](deploy/README.md)。

### 2. 登记录制并确认能回放

1. 将录制目录上传到七牛 Kodo，保留 `meta/`、`data/` 和 `videos/` 的相对路径。
2. 在「平台管理 → 存储管理」添加可读的「录制来源」，并在「结果存储」启用一个独立的可读写七牛目录。工作流输出、校对和训练发布会写入该目录。
3. 在「数据集 → 新建数据集」选择直接包含 `meta/info.json` 的云目录，点击「创建数据集」。打开一条 Episode（单条录制），切换机位，确认视频和状态轨迹能同步回放。

已有 MCAP、DB3、ROS 1 bag 或 HDF5 录制，可在同一入口登记并转换。要接入现场设备，进入「数据采集」，接收 ROS 2 消息或通过 HTTP 上传，封存后再登记为数据集。详见[采集与格式说明](prd/hardware-api.md)。

### 3. 跑通第一条工作流

在「工作流 → 新建工作流」中选中「输入数据集」节点，选择刚登记的数据集，将它的输出端口连到「输出数据集」节点。点击「运行全部」。完成后在输出节点点击「查看结果数据集」，核对录制和已有标注。直连会保留已有标注，适合先确认存储和发布链路。

### 4. 批量标注并校对

在「平台管理 → 大模型配置」填入支持视频的 OpenAI 兼容服务。回到画布，通过底栏「＋ → 工作节点」添加「动作时序标注」。断开原来的直连，再按下面的顺序连线。

```text
输入数据集 → 动作时序标注 → 输出数据集
```

在动作节点选择机位，点击「运行全部」生成动作区间和子任务指令。打开结果数据集，在时间轴上点击区间查看对应画面，再用「编辑」调整时间或指令，选「保存到云端」。修改会写入当前数据集。

需要识别操作对象或匹配候选步骤时，可以把「交互物品识别」接在动作节点前，把「候选 SOP 时序标注」接在动作节点后。模型配置、字段绑定和质检见[使用指南](docs/guide.md#批量生成动作标注)及[算子说明](docs/operators.md)。

[![工作流画布连接物品识别、动作时序标注和 SOP 匹配](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

[![在同一时间轴校对相机画面、关节曲线和动作区间](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

### 5. 交给训练或导出文件

- **用 SDK 取数。** 进入「发布训练」，选择校对后的数据集，设置接入方式、动作窗口和验证比例。核对去重结果与质量报告后发布。从「通用 → API Keys」创建 Key，在该版本的「调用数据集」页关联它，复制试读代码到训练机运行。SDK 会按需下载和缓存分片。详见[训练发布](docs/training.md)与 [Python SDK](sdk/python/README.md)。
- **交付 LeRobot V3 文件。** 在数据集详情打开「存储与读取 → 导出 LeRobot 文件」，等导出完成后从目标目录读取视频、轨迹和标注。详见[导出说明](docs/guide.md#校对与交付)。

## 本地试读

从仓库根目录运行以下命令，只需 Bash、Python 3 和 uv。首次下载约 244 MiB。命令读取 SO-101 样例首帧的总任务、状态、动作和两路 RGB 图像，无需启动工作台或配置七牛。

```sh
bash install.sh --download-test-data
uv run --no-project --python 3.12 \
  --with './frontend/public/sdk/pilas_dataset-0.5.0-py3-none-any.whl[video]' python - <<'PY'
from pilas_dataset import Dataset

with Dataset.open_lerobot("test_data/clips/so101-d1v2-cube-pick-place-clip") as dataset:
    frame = dataset.episode(0).frame(0, cameras=["front", "wrist"])
    print(frame.instruction)
    print("state", frame.state.shape, "action", frame.action.shape)
    print("front", frame.images["front"].shape, "wrist", frame.images["wrist"].shape)
PY
```

```text
Place the blue cube in the box
state (6,) action (6,)
front (480, 854, 3) wrist (480, 640, 3)
```

想把同一份样例放进工作台，可上传 `test_data/clips/so101-d1v2-cube-pick-place-clip/`，从[登记录制](#2-登记录制并确认能回放)继续。

## 更多入口

| 要做什么                     | 从哪里开始                                                                                                     |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------- |
| 在工作台单独测试算子         | [算子广场与标注示例](docs/guide.md#算子广场)                                                                   |
| 在自己的程序中提交任务       | [REST API 提交与查询示例](prd/developer.md#quickstart)                                                         |
| 批量处理云目录或合并多路数据 | [分区作业](docs/engineering/datasets.md#分区与容量边界) · [多路输入](docs/workflows/multi-input.md)            |
| 用公开样例自动跑完整链路     | [安装版 `pi-las demo`](deploy/README.md#公开测试数据) · [源码版 `make demo`](docs/development.md#真实链路验收) |
| 开发 PI-LAS 或扩展算子       | [开发指南](docs/development.md) · [工作节点](api/service/worknode/README.md) · [系统设计](prd/README.md)       |

[MIT 许可](LICENSE)

<sub>演示素材取自 lsalomme 的 <a href="deploy/README.md#公开测试数据">SO-101 录制</a>（<a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>），经剪辑、缩放和拼排，叠加实测曲线与动作标注。</sub>
