<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<p align="center">
  <strong>开源的机器人数据标注工作台</strong><br>
  采集多机位录制，批量标注和校对动作，再导出 LeRobot V3 数据集或发布给训练机。
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center">
  <a href="#为什么用-pi-las">为什么用 PI-LAS</a> ·
  <a href="#docker-启动">Docker 启动</a> ·
  <a href="#源码开发">源码开发</a> ·
  <a href="#管理命令">管理命令</a> ·
  <a href="#运行工作流">运行工作流</a> ·
  <a href="#采集与训练">采集与训练</a> ·
  <a href="#管理-api-key">API Keys</a> ·
  <a href="prd/developer.md#quickstart">API</a> ·
  <a href="README.en.md">English</a>
</p>

[![SO-101 夹着蓝色方块移向橙色盒子，右侧显示第 120 帧的关节数据，下方时间轴选中了 Move 片段](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

这条 8 秒的 SO-101 录制标出了**接近、夹取、移动、松开**四个动作。选中时间轴上的 **Move（3–5 秒）**，就能对照视频和关节曲线，逐帧核对夹爪何时开始移动、何时到达盒子上方。

## 为什么用 PI-LAS

机器人团队要把多机位录制整理成训练数据，通常需要逐条切分动作、核对标注，再把结果和原始录制对齐。PI-LAS 把这些步骤放在同一个工作台里。

- **统一录制格式。** 登记 LeRobot V3、MCAP、ROS 2 DB3、ROS 1 bag 或 HDF5 目录。原始容器登记后在后台转换一次。就绪后可在工作流复用 LeRobot V3 数据集。登记前请核对[通道与时间要求](prd/hardware-api.md#转换为-lerobot-v3)。
- **批量生成初稿。** 在画布上连接物品识别、动作标注和操作步骤匹配，让视频模型逐条处理录制（Episode）。团队可以在下一批数据上复用同一套流程。
- **对照视频校对。** 沿时间轴定位动作，切换机位核对细节，调整区间或修改描述。校对结果另存为新数据集，原始录制和上一版标注都会保留。
- **把结果交给训练脚本。** 导出的 LeRobot V3 数据集保留录制与标注的对应关系。可以从 JSONL 逐条读取标注，也可以从 Parquet 读取每条录制的动作区间。

## 快速开始

### Docker 启动

在 Linux AMD64 服务器上准备 Docker、Docker Compose v2.30+、Bash 和 wget。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

已有源码时，可在仓库根目录直接执行 `bash install.sh` 安装已发布的镜像。按提示创建首位管理员，打开 [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login) 登录。远程部署请先设置 [SSH 端口转发或 HTTPS 代理](deploy/README.md#远程访问)。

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

## 管理命令

`pi-las` 管理安装脚本创建的 Docker 实例。在服务器终端直接运行，或在实例目录使用 `./bin/pi-las`。源码开发用 `make`，默认使用独立的数据库和账号。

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

首次升级到支持完整查看 API Key 的版本前，请先[刷新管理命令](deploy/README.md#命令行管理)，再运行 `pi-las upgrade`。升级会保留数据卷并自动备份。恢复时请配套使用同一批次的数据库和网关密钥。

[本机构建镜像](deploy/README.md#从源码启动) · [备份与恢复](deploy/README.md#更新备份与恢复)

## 运行工作流

上图的「方块入盒」标注来自下面这条工作流。三个算子依次识别蓝色方块、划分动作区间、匹配预设操作步骤。打开最右侧的输出数据集，就能回看标注结果。

[![PI-LAS 工作流画布，从输入数据集经过物品识别、动作标注和操作步骤匹配，生成输出数据集](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

1. **接入一小批录制。** 管理员在「平台管理 → 存储管理」配置七牛 Kodo 录制来源。在「数据集」中选择直接包含 `meta/info.json` 的 LeRobot V3 目录，登记后[预览一条录制](docs/guide.md#登记数据集并预览录制)。
2. **先检查录制能否正常读取。** 新建工作流，将「输入数据集」直接连到「输出数据集」，选择刚登记的数据集并点击「运行全部」。从输出节点打开新数据集，应能看到原录制和已有标注。这一步不调用模型，也不生成新标注。
3. **批量生成标注。** 管理员配置[支持视频输入的模型](prd/developer.md#三个视频标注算子)后，在输入和输出之间加入「交互物品识别 → 动作时序标注」。选择机位，把物品识别结果传给动作节点，点击「运行全部」。如需核对标准操作流程（SOP），可再接入「候选 SOP 时序标注」并[填写候选步骤](docs/guide.md#批量生成动作标注)。
4. **校对并交付。** 在结果数据集对照视频调整动作区间，点击「保存为新数据集」。管理员配置独立的结果存储后，即可[导出到七牛云](docs/guide.md#校对与交付)。下游可用 `_SUCCESS.json` 核验导出文件。

## 采集与训练

1. **采集录制。** 在「数据采集」选择 ROS 2 订阅或 API 上传。使用 [API 上传](prd/hardware-api.md)时，创建录制并选择工作台 Key。设备用录制编号和该 Key 上传分片。封存后点击「登记数据集」，团队就能在工作流里使用它。
2. **发布训练数据。** 在「发布训练」选择就绪的数据集和接入方式，核对重复示范、质量报告及训练集与验证集的划分。确认发布后，在「调用数据集」关联 API Key。
3. **在训练机上试读。** 安装 [Python SDK](sdk/python/README.md)，用调用页的示例读取第一条示范。SDK 按需下载分片，支持通用 Python、π0.7 数据准备和 LingBot-VLA 的 SO-101 映射。训练由你自己的训练器执行。

## 管理 API Key

所有启用成员都能在「通用 → API Keys」创建 Key。**创建人和平台管理员每次打开页面都能看到完整 Key**，可以复制、隐藏或再次显示。其他成员可以查看名称和编号，选择该 Key 关联录制或训练版本，但看不到完整值。

- **调用。** [设备上传、算子调用和训练取数](prd/developer.md#统一-api-key)都使用工作台 API Key。训练调用页会为有查看权限的人自动填入关联的完整 Key。分享或提交示例前，点击「改用环境变量」，在训练机上通过密钥管理工具设置 `PILAS_API_KEY`。
- **升级。** 旧 Key 只有摘要时仍可使用。管理员可点击「显示」，输入原值并选择「核验并显示」，之后即可再次查看。原值遗失时请创建新 Key，更新调用方和资源关联，再由管理员删除旧 Key。删除后，使用它的所有后续请求都会失效。
- **设备迁移。** 旧设备专用凭证在升级后失效。未过期且仍在等待或接收的上传录制可关联工作台 Key，使用 `POST /v1/captures/{recording_id}` 续传，已有分片和到期时间保持不变。

## 算子广场

六个内置算子既能接入工作流，也能通过 [API](prd/developer.md#quickstart) 单独调用。点击下表中的名称即可查看仓库里的示例输出。**在线测试会提交真实任务**，可能向对应服务发送视频或链接并产生费用。

| 用途                             | 算子与示例输出                                                                                                                                                                                                                                                                      | 运行依赖                                      |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------- |
| 识别物品、标记动作、匹配操作步骤 | [交互物品识别](api/service/operator/embodiedcaption/objectrecognition/examples/output.json) · [动作时序标注](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) · [候选 SOP 时序标注](api/service/operator/embodiedcaption/soptimeline/examples/output.json) | [视频模型](prd/developer.md#三个视频标注算子) |
| 找出需要拆分或复核的片段         | [具身标注质检](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json)                                                                                                                                                                         | [大模型](prd/developer.md#annotation-quality) |
| 检查视频异常、提取深度信息       | [具身数据预检](api/service/operator/las/precheck/examples/output.json) · [视觉深度估计](api/service/operator/las/depth/examples/output.json)                                                                                                                                        | [火山 LAS](prd/developer.md#las)              |

[![算子广场提供六个算子的样片、参数说明、在线测试和 API 接入入口](docs/images/operators.png)](docs/images/operators.png)

## 文档

[使用指南](docs/guide.md) · [部署手册](deploy/README.md) · [开发与测试](docs/development.md#测试与覆盖率) · [API 接入](prd/developer.md) · [编写算子并接入工作流](api/service/worknode/README.md) · [MIT 许可](LICENSE)
