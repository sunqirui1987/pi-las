<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">开源具身智能数据管线 · Robotics Data Pipeline</h2>

<p align="center">
  接入 ROS 2 设备或已有录制，在自托管工作台中用可视化工作流批量完成 AI 标注和质检。<br>
  导出 LeRobot V3 数据集，或发布固定版本，让训练机通过 Python SDK 按需读取。
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center">
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="#公开样例">8 个数据集与 11 条工作流</a> ·
  <a href="#python-sdk">Python SDK</a> ·
  <a href="prd/developer.md#quickstart">REST API</a> ·
  <a href="README.en.md">English</a>
</p>

[![SO-101 将蓝色方块放入盒中，前置与腕部相机、四段动作标注和夹爪位置曲线同步回放](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

<p align="center">
  <a href="#采集与格式统一"><strong>采集与格式统一</strong></a> →
  <a href="#可视化编排与批量标注"><strong>批量标注</strong></a> →
  <a href="#自动质检与逐帧校对"><strong>质检与校对</strong></a> →
  <a href="#数据集交付与训练接入"><strong>去重与发布</strong></a> →
  <a href="#python-sdk"><strong>训练取数</strong></a>
</p>

## 采集与格式统一

**把不同设备、不同批次的录制统一成 LeRobot V3。** 团队可以在同一套工作流里处理现场采集和历史数据，保留原始文件。同一目录的同一修订只需转换一次，后续任务直接复用。

| 数据来源 | 接入方式 |
| --- | --- |
| [ROS 2 设备](prd/hardware-api.md#网关接收-ros-2) | 网关订阅指定话题，按时间对齐相机、关节状态和控制指令，封存后登记为共享数据集 |
| [设备 API](prd/hardware-api.md#设备通过-http-上传) | 用录制编号和关联的工作台 API Key 分片上传，中断后可在录制有效期内补传 |
| [七牛 Kodo 目录](docs/guide.md#登记数据集并预览录制) | 直接读取 LeRobot V3，或在后台转换符合[通道与时间要求](prd/hardware-api.md#转换为-lerobot-v3)的 MCAP、ROS 2 DB3、ROS 1 bag 和 HDF5 |

**一次提交，按目录批量处理。** 在「数据集 → [分区作业](prd/dataset-architecture-review.md#分区与容量边界)」选择父目录，每个直接子目录放一份录制，格式可以不同。指定已保存的单输入工作流和导出目录，即可批量完成登记、转换、处理和导出。单个分区失败不影响其他分区交付，失败项保留检查点，便于单独排查和恢复。

## 可视化编排与批量标注

**一套工作流，复用到多批录制。** 在画布上将物品识别结果传给动作标注节点，自动生成带起止时间的动作序列，再与标准操作步骤（SOP）匹配。发起人可以逐个查看节点的中间结果，整条流程成功后，团队即可使用输出数据集。

[![工作流画布实拍，输入数据集依次经过交互物品识别、动作时序标注和候选 SOP 时序标注，输出数据集已发布](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

- **并行处理多个机位。** 前置和腕部视频可分支分析，按原始录制合并标注。不同批次可[按指定顺序追加](docs/guide.md#连接多路数据)，保留每条示范的来源。
- **减少重复推理。** 「运行全部」按节点和单条录制（Episode）复用有效结果。修改参数后，只需重算受影响的部分。
- **从失败处继续。** 运行记录能定位到录制和分段。明确失败后，原发起人可在输入、画布和依赖未变时继续未完成步骤。上游结果未知时，系统不会自动重发。

[搭建标注工作流](docs/guide.md#批量生成动作标注) · [查看 11 条工作流定义](api/cmd/load-test-data/workflows.json) · [开发自定义算子](api/service/worknode/README.md)

## 自动质检与逐帧校对

**把复核范围缩小到具体片段。** 视频预检能定位黑屏等异常时段。标注质检会逐段给出判断、画面证据和修改建议，帮助标注员优先处理漏切、描述不符或证据不足的片段。

[![具身标注质检内置示例，左边是电路板操作视频，右边列出逐段判断、漏切证据和修改建议](docs/images/operators.png)](docs/images/operators.png)

**在同一条时间轴上核对视频、关节轨迹和动作标签。** 点选动作即可定位原片，切换机位检查细节，逐帧对比实际状态与控制指令。修正区间和描述后，校对结果另存为新数据集，原始录制和上一版标注都能保留。

[![工作台的标注校对界面，同步显示相机画面、关节位置曲线、动作区间与文字描述](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

### 算子广场

**6 个内置算子**可在画布上组合，也能通过 [REST API](prd/developer.md#quickstart) 单独接入已有数据管线。点击算子名可直接查看示例输出。

| 算子与示例输出 | 输出内容 | 运行依赖 |
| --- | --- | --- |
| [交互物品识别](api/service/operator/embodiedcaption/objectrecognition/examples/output.json) | 机械臂与物品的对应关系、接触时段和画面证据 | [视频模型](prd/developer.md#三个视频标注算子) |
| [动作时序标注](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) | 任务描述、动作类型、起止时间 | 视频模型 |
| [候选 SOP 时序标注](api/service/operator/embodiedcaption/soptimeline/examples/output.json) | 实际发生的候选步骤及对应视频区间 | 视频模型 |
| [具身标注质检](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json) | 逐段判断、证据与修改建议 | [大模型](prd/developer.md#annotation-quality) |
| [具身数据预检](api/service/operator/las/precheck/examples/output.json) | 黑屏等异常发生的时间段 | [火山 LAS](prd/developer.md#las) |
| [视觉深度估计](api/service/operator/las/depth/examples/output.json) | 单目或双目视频的深度产物清单、帧数和帧率 | 火山 LAS |

**在线测试会提交真实任务。** 运行前请核对视频或链接的外发授权及服务费用。

## 数据集交付与训练接入

**同一份结果可以导出成文件，也可以发布为训练版本。**

- **[导出 LeRobot V3](docs/guide.md#校对与交付)**。配置独立的七牛结果存储后，用 JSONL 逐条读取标注，从 Parquet 获取动作区间，用 `_SUCCESS.json` 核验文件。中断后再次导出会检查并复用已写入的相同文件。
- **[发布训练版本](prd/vla-training-review.md)**。合并多个数据集时，按原始示范去重，保留各来源的标注。训练集与验证集按完整示范划分，同一条示范不会跨集。

<p align="center">
  <a href="docs/images/training-setup.webp"><img src="docs/images/training-setup.webp" width="62%" alt="训练配置，选择 LingBot-VLA 的 SO-101 双机位映射，设置 16 步动作窗口和 25% 验证比例"></a>
  <a href="docs/images/training-dedup.webp"><img src="docs/images/training-dedup.webp" width="36%" alt="重复示范预检，40 条输入中有 8 条重复，合并后保留 32 条"></a>
</p>

上图中，发布预检在 40 条输入中识别出 8 条重复示范。去重后保留 32 条，按 25% 的验证比例划分为 **24 条训练示范、8 条验证示范**。发布时固定来源修订、标注摘要、数据划分和动作窗口，方便团队用同一版本复现实验。

### Python SDK

训练机通过 [Python SDK](sdk/python/README.md) 先读取版本清单，再按需下载并缓存分片，无需预先复制整库。支持通用 Python 和 PyTorch 组批、π0.7 输入准备及 LingBot-VLA 的 SO-101 字段映射。模型训练由自己的训练器执行。

在「发布训练 → 调用数据集」关联 [API Key](#管理-api-key) 后，可直接获取该版本的试读与训练器接入示例。已有本地数据时，可用 `Dataset.open_lerobot` 读取原始目录，或用 [`Dataset.open_export`](sdk/python/README.md#本地-lerobot-v3) 读取带标注的完整交付目录。

<details>
<summary>本地试读双机位图像、关节状态与控制指令，无需部署工作台</summary>

在仓库根目录使用 Python 3.10+ 和 Make。首次下载约 244 MiB 的公开样例。

```sh
make test_data
python -m pip install "./frontend/public/sdk/pilas_dataset-0.3.0-py3-none-any.whl[video]"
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

</details>

## 快速开始

[Docker 启动](#docker-启动) · [导入样例](#公开样例) · [源码开发](#源码开发) · [API Keys](#管理-api-key) · [管理命令](#管理命令)

### Docker 启动

在 Linux AMD64 服务器上准备 Docker、Docker Compose v2.30+、Bash 和 wget。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

已有源码时，可在仓库根目录直接执行 `bash install.sh` 安装已发布的镜像。按提示创建首位管理员，打开 [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login) 登录。远程部署请先设置 [SSH 端口转发或 HTTPS 代理](deploy/README.md#远程访问)。

### 公开样例

[![四个 SO-101 任务的实录画面，依次为方块入盒、打开耳机盒、放笔入杯和推盒](docs/images/so101-tasks.webp)](deploy/README.md#公开测试数据)

1. 管理员在「平台管理 → 存储管理」配置可读写的七牛 Kodo 录制来源。服务器安装 Python 3 后，运行 [`pi-las test_data`](deploy/README.md#公开测试数据)，上传录制并登记 **8 个数据集、11 条工作流**。导入不会运行算子。
2. **先试无需模型的流程。** 打开工作流 11，按[输入清单](deploy/README.md#公开测试数据)选择四个完整数据集，点击「运行全部」。每个任务各有 8 条录制，输出共 32 条。也可以新建画布，直接连接输入和输出，检查自己的数据能否读取。
3. **再复现动作标注。** 配置[支持视频输入的模型](prd/developer.md#三个视频标注算子)，打开工作流 01，选「蓝色方块入盒」8 秒片段，核对模型和机位后运行。从输出节点打开时间轴，按实际结果校对。

样例来自 lsalomme 的 [SO-101 录制](deploy/README.md#公开测试数据)，采用 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)。本文对视频做了截取、缩放和拼排，并在动图中叠加实测曲线与示例标注。

### 源码开发

准备 Go 1.25、Node.js 24、npm、Make、Docker Compose 和带 libx264 的 FFmpeg。

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
make config
```

1. 在 `configs/postgres.yaml` 的 `POSTGRES_PASSWORD` 和 `configs/config.yaml` 的 `database_url` 中设置相同的数据库密码。
2. 在 `configs/config.yaml` 填写 `admin.email`、`admin.name` 和 `admin.password`，然后依次执行以下命令。

```sh
make pg
make migrate
make ui-install
make run
```

打开 [开发工作台](http://127.0.0.1:3000/login) 登录。按 `Ctrl+C` 停止前后端。数据库运行时，下次只需执行 `make run`。更多命令见[开发与测试指南](docs/development.md#本地开发)。

## 管理 API Key

所有启用成员都能在「通用 → API Keys」创建 Key。**创建人和平台管理员每次打开页面都能看到完整 Key**，可以复制、隐藏或再次显示。其他成员可以查看名称和编号，选择该 Key 关联录制或训练版本，但看不到完整值。

[设备上传、算子调用和训练取数](prd/developer.md#统一-api-key)都使用工作台 API Key。训练调用页会为有查看权限的人自动填入关联的完整 Key。分享或提交示例前，点击「改用环境变量」，在训练机上通过密钥管理工具设置 `PILAS_API_KEY`。



&nbsp;

## 管理命令

`pi-las` 管理安装脚本创建的 Docker 实例。在服务器终端直接运行，或在实例目录使用 `./bin/pi-las`。源码开发用 `make`，默认使用独立的数据库和账号。

<details>
<summary>展开全部管理命令</summary>

| 命令 | 用途 |
| --- | --- |
| `pi-las` | 打开管理菜单 |
| `pi-las info` | 查看登录地址、实例目录和版本 |
| `pi-las init-admin` | 创建首位管理员，已有账号保持不变 |
| `pi-las admin` | 恢复已有管理员的邮箱和密码 |
| `pi-las test_data` | 下载 [SO-101 测试数据](deploy/README.md#公开测试数据)，上传录制并登记 8 个数据集和 11 条工作流 |
| `pi-las start` | 启动服务并等待就绪 |
| `pi-las stop` | 停止服务，保留数据 |
| `pi-las restart` | 重启网关和控制台 |
| `pi-las status` | 查看各服务的运行状态 |
| `pi-las doctor` | 检查配置、数据库连接、服务健康和磁盘空间 |
| `pi-las startup-logs` | 排查初始化、迁移和服务启动失败 |
| `pi-las logs` | 查看网关日志 |
| `pi-las web-logs` | 查看控制台日志 |
| `pi-las stats` | 查看 CPU 和内存占用 |
| `pi-las config` | 查看脱敏后的运行配置 |
| `pi-las backup` | 备份数据库、密钥和部署文件 |
| `pi-las backups` | 列出本地备份 |
| `pi-las upgrade` | 备份并升级到最新可用版本 |
| `pi-las reinstall` | 重装当前版本，保留数据 |
| `pi-las uninstall` | 卸载服务，保留数据卷和管理命令 |
| `pi-las purge` | **备份后删除本实例的数据卷** |
| `pi-las help` | 显示命令菜单并退出 |

</details>

首次升级到支持完整查看 API Key 的版本前，请先[刷新管理命令](deploy/README.md#命令行管理)，再运行 `pi-las upgrade`。升级会保留数据卷并自动备份。恢复时请配套使用同一批次的数据库和网关密钥。

[本机构建镜像](deploy/README.md#从源码启动) · [备份与恢复](deploy/README.md#更新备份与恢复)

## 文档

[使用指南](docs/guide.md) · [部署手册](deploy/README.md) · [开发与测试](docs/development.md#测试与覆盖率) · [API 接入](prd/developer.md) · [编写算子并接入工作流](api/service/worknode/README.md) · [MIT 许可](LICENSE)
