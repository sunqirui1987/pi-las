<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<p align="center">
  <strong>开源的机器人数据标注工作台</strong><br>
  从多机位视频中批量生成动作时间轴，逐段校对，导出 LeRobot V3 数据集。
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
  <a href="#源码运行">源码运行</a> ·
  <a href="#运行工作流">运行工作流</a> ·
  <a href="prd/developer.md#quickstart">API</a> ·
  <a href="README.en.md">English</a>
</p>

[![标注结果预览，原视频下方的时间轴显示各段动作，选中片段可查看起止时间和动作描述](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

完成动作标注后，每条录制都有一条时间轴。选中一个片段，就能对照原视频查看**动作类型、起止时间和文字描述**。

## 为什么用 PI-LAS

机器人团队要把多机位录制整理成训练数据，通常需要逐条切分动作、核对标注，再把结果和原始录制对齐。PI-LAS 把这些步骤放在同一个工作台里。

- **统一录制格式。** 登记 LeRobot V3、MCAP、ROS 2 DB3、ROS 1 bag 或 HDF5 目录。原始容器登记后在后台转换一次。就绪后可在工作流复用 LeRobot V3 数据集。登记前请核对[通道与时间要求](prd/hardware-api.md#转换为-lerobot-v3)。
- **批量生成初稿。** 在画布上连接物品识别、动作标注和操作步骤匹配，让视频模型逐条处理录制（Episode）。团队可以在下一批数据上复用同一套流程。
- **对照视频校对。** 沿时间轴定位动作，切换机位核对细节，调整区间或修改描述。校对结果另存为新数据集，原始录制和上一版标注都会保留。
- **把结果交给训练脚本。** 导出的 LeRobot V3 数据集保留录制与标注的对应关系。可以从 JSONL 逐条读取标注，也可以从 Parquet 读取每条录制的动作区间。

## 快速开始

登录工作台和浏览[算子示例](#算子广场)无需云服务密钥。想先试用，选 [Docker 启动](#docker-启动)。要修改 Go 后端或 Next.js 前端，选[源码运行](#源码运行)。Docker 部署与本地开发默认使用独立的数据库和账号。

### Docker 启动

#### 一条命令安装

Linux AMD64 服务器需装好 Docker、Docker Compose v2.30+、Bash 和 wget。已有源码时，在仓库根目录直接执行 [`install.sh`](install.sh)。

```sh
bash install.sh
```

也可以从仓库直接下载安装脚本，无需克隆项目或创建 GitHub Release。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

脚本在当前目录新建 `pi-las/`，写入 `docker-compose.yml` 和配套文件，按 main 分支最近一次成功的 Docker 发布拉取同一提交的 [API 镜像](https://github.com/sunqirui1987/pi-las/pkgs/container/pi-las-api) 和 [Web 镜像](https://github.com/sunqirui1987/pi-las/pkgs/container/pi-las-web)。服务就绪后，按提示创建管理员，打开 [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login)。在远程服务器安装时，使用 [SSH 端口转发或 HTTPS 反向代理](deploy/README.md#远程访问)。

安装后，在服务器终端输入 `pi-las` 打开管理面板，按编号操作。也可直接执行命令。

```sh
pi-las info
pi-las doctor
pi-las config
pi-las admin
pi-las backup
pi-las upgrade
```

服务器菜单 8 可恢复管理员邮箱和密码，无需原密码，成功后旧会话失效。`pi-las reinstall` 同版本重装，`pi-las uninstall` 卸载服务，两者都保留数据卷。

升级会重新查询最新发布，拉取成功后短暂停止应用、备份并迁移。源码领先于已发布镜像时不会自动降级。已有实例可[单独安装管理命令](deploy/README.md#命令行管理)。

如果想**只生成文件，稍后自己启动**，请改用下面的命令。两种方式都不会覆盖已有的 `pi-las/` 目录。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash -s -- --install-only
```

准备启动时执行下面三条命令。最后一条仅用于创建首位管理员。

```sh
cd pi-las
docker compose up -d --wait
docker compose run --rm admin
```

本地脚本也支持 `bash install.sh --install-only`，此时管理命令在实例目录的 `./bin/pi-las`。[指定镜像版本、校验安装脚本和升级](deploy/README.md#版本安装)

#### 在本机构建镜像

要运行当前源码，在**仓库根目录**构建并启动。宿主机无需安装 Go、Node.js 或 PostgreSQL。

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
docker compose up -d --build
```

#### 首次登录与日常管理

进入部署目录（脚本安装为 `cd pi-las`）。如果还没有创建或[预配管理员](deploy/README.md#首次部署与再次启动)，执行以下命令。

```sh
docker compose run --rm admin
```

按提示输入邮箱和密码（至少 12 个字符，最多 72 字节），然后打开 [http://127.0.0.1:13000/login](http://127.0.0.1:13000/login) 登录工作台。后续命令也在同一目录执行。

| 常用操作       | 命令                                                              |
| -------------- | ----------------------------------------------------------------- |
| 查看状态       | `docker compose ps -a`                                            |
| 排查启动失败   | `docker compose logs --tail=100 prepare postgres migrate api web` |
| 停止并保留数据 | `docker compose down`                                             |
| 再次启动       | `docker compose up -d`                                            |

`prepare` 和 `migrate` 正常完成后会显示 `Exited (0)`。**不要给 `down` 加 `-v`**，这会删除数据库和密钥所在的卷。[更换端口、使用预构建镜像与备份恢复](deploy/README.md)

### 源码运行

准备 Go 1.25、Node.js 24、npm、Make 和 Docker Compose。下面用 Docker 运行开发数据库，前后端直接在本机运行。预览和裁剪视频还需要带 `libx264` 的 FFmpeg。

**1. 获取源码并生成本地配置。** 已有仓库可直接在根目录执行 `make config`，已有配置会保留。

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
make config
```

**2. 编辑生成的两个文件。** 只修改本地副本，不要提交密码。

| 本地文件                | 首次运行需要填写的内容                                                                                                                        |
| ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `configs/postgres.yaml` | 将 `POSTGRES_PASSWORD` 的占位值替换为自选数据库密码。                                                                                         |
| `configs/config.yaml`   | 将 `database_url` 中的 `REPLACE_WITH_LOCAL_PASSWORD` 换成同一密码。填写 `admin.email`、`admin.name` 和 `admin.password`，用于创建首位管理员。 |

数据库密码建议使用随机字母和数字，避免 URL 特殊字符。管理员密码单独设置，至少 12 个字符，最多 72 字节。

**3. 启动开发环境。**

```sh
make pg          # 启动 PostgreSQL，默认端口 54110
make migrate     # 初始化数据库、登记算子并创建首位管理员
make ui-install  # 安装前端依赖
make run         # 同时启动 Go 网关和 Next.js 控制台
```

打开 [http://127.0.0.1:3000/login](http://127.0.0.1:3000/login)，用刚才填写的管理员邮箱和密码登录。Go 网关默认监听 `127.0.0.1:8080`。首次登录后可从本地配置删除整个 `admin` 段。

按 `Ctrl+C` 停止前后端，开发数据库会继续运行。下次确认数据库已启动后执行 `make run` 即可。数据库结构或算子清单更新时，先执行 `make migrate`。[开发与测试指南](docs/development.md)

### 七牛云一键部署

<a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main" target="_blank" rel="noopener noreferrer" title="在新标签页打开七牛部署 · GitHub 上请按住 ⌘ 或 Ctrl 点击"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" width="172" alt="Deploy on Qiniu"></a>

也可以直接在七牛云部署，无需克隆仓库。若未预配管理员，从沙箱文件系统复制一次性设置码，按[首次登录指南](deploy/qiniu/README.md#首次登录)在浏览器中创建管理员。

## 运行工作流

[![PI-LAS 工作流画布，从输入数据集经过物品识别、动作标注和操作步骤匹配，生成输出数据集](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

1. **接入一小批录制。** 管理员在「平台管理 → 存储管理」配置七牛 Kodo 录制来源。在「数据集」中选择直接包含 `meta/info.json` 的 LeRobot V3 目录，登记后[预览一条录制](docs/guide.md#登记数据集并预览录制)。
2. **先检查录制能否正常读取。** 新建工作流，将「输入数据集」直接连到「输出数据集」，选择刚登记的数据集并点击「运行全部」。从输出节点打开新数据集，应能看到原录制和已有标注。这一步不调用模型，也不生成新标注。
3. **批量生成标注。** 管理员配置[支持视频输入的模型](prd/developer.md#三个视频标注算子)后，在输入和输出之间加入「交互物品识别 → 动作时序标注」。选择机位，把物品识别结果传给动作节点，点击「运行全部」。如需核对标准操作流程（SOP），可再接入「候选 SOP 时序标注」并[填写候选步骤](docs/guide.md#批量生成动作标注)。
4. **校对并交付。** 在结果数据集对照视频调整动作区间，点击「保存为新数据集」。管理员配置独立的结果存储后，即可[导出到七牛云](docs/guide.md#校对与交付)。下游可用 `_SUCCESS.json` 核验导出文件。

## 算子广场

六个内置算子既能接入工作流，也能通过 [API](prd/developer.md#quickstart) 单独调用。点击下表中的名称即可查看仓库里的示例输出。**在线测试会提交真实任务**，可能向对应服务发送视频或链接并产生费用。

| 用途                             | 算子与示例输出                                                                                                                                                                                                                                                                      | 运行依赖                                      |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------- |
| 识别物品、标记动作、匹配操作步骤 | [交互物品识别](api/service/operator/embodiedcaption/objectrecognition/examples/output.json) · [动作时序标注](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) · [候选 SOP 时序标注](api/service/operator/embodiedcaption/soptimeline/examples/output.json) | [视频模型](prd/developer.md#三个视频标注算子) |
| 找出需要拆分或复核的片段         | [具身标注质检](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json)                                                                                                                                                                         | [大模型](prd/developer.md#annotation-quality) |
| 检查视频异常、提取深度信息       | [具身数据预检](api/service/operator/las/precheck/examples/output.json) · [视觉深度估计](api/service/operator/las/depth/examples/output.json)                                                                                                                                        | [火山 LAS](prd/developer.md#las)              |

[![算子广场提供六个算子的样片、参数说明、在线测试和 API 接入入口](docs/images/operators.png)](docs/images/operators.png)

## 文档

[使用指南](docs/guide.md) · [部署手册](deploy/README.md) · [算子和工作流验收](docs/development.md#一次验收算子和工作流) · [API 接入](prd/developer.md) · [编写算子并接入工作流](api/service/worknode/README.md) · [MIT 许可](LICENSE)
