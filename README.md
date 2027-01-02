<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">开源具身智能数据管线 · Robotics Data Pipeline</h2>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="Docker 构建状态"></a>
  <a href="https://github.com/sunqirui1987/pi-las/releases"><img src="https://img.shields.io/github/v/release/sunqirui1987/pi-las.svg?label=release&amp;logo=github" alt="GitHub Releases"></a>
  <a href="https://pkg.go.dev/github.com/sunqirui1987/pi-las#section-directories"><img src="https://pkg.go.dev/badge/github.com/sunqirui1987/pi-las.svg" alt="GoDoc"></a>
  <a href="docs/benchmark.md"><img src="https://img.shields.io/badge/benchmark-LeRobot_V3-yellowgreen" alt="LeRobot V3 基准测试"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="代码覆盖率"></a>
</p>

<p align="center">
  接入机器人多机位视频、关节状态和控制指令，在自托管工作台批量标注、逐帧校对。<br>
  将结果导出为 LeRobot V3，或发布固定版本供训练机通过 Python 读取。
</p>

<p align="center">
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="#源代码开发"><strong>源代码开发</strong></a> ·
  <a href="README.en.md">English</a>
</p>

[![SO-101 将蓝色方块放入盒中，前置与腕部相机、动作标注和夹爪位置曲线同步回放](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

## 快速开始

### 安装并登录

在 Linux AMD64 主机上准备 Docker、Docker Compose v2.30+、Bash 和 wget。在希望存放工作台的目录执行以下命令，安装脚本会创建 `./pi-las/` 并启动服务。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

按提示创建管理员。安装完成后，在同一台主机上运行以下命令。

```sh
pi-las          # 列出管理命令
pi-las info     # 查看登录地址、版本和服务状态
```

用管理员账号登录 [PI-LAS 工作台](http://127.0.0.1:13000/login)。如果安装在远程服务器上，请先[配置 SSH 端口转发](deploy/README.md#远程访问)。服务启停、账号管理和升级备份见[部署手册](deploy/README.md)。

### 运行第一条工作流

准备一份 LeRobot V3 录制和一个七牛 Kodo 空间。先将输入直接连到输出，验证录制能否回放、结果能否保存。这个流程无需配置模型。

1. **配置存储。** 将录制目录上传到 Kodo，保留 `meta/`、`data/` 和 `videos/` 的相对路径。在「平台管理 → 存储管理」添加可读的录制来源，另选一个可读写目录启用为结果存储。
2. **预览录制。** 在「数据集 → 新建数据集」选择直接包含 `meta/info.json` 的目录。创建后打开一条 Episode，切换机位，确认视频与状态轨迹同步。
3. **检查输出。** 在「工作流 → 新建工作流」为「输入数据集」选择刚创建的数据集，连到「输出数据集」，点击「运行全部」。完成后在输出节点点击「查看结果数据集」，核对录制和已有标注。

配置支持视频的模型后，可以在两个节点之间加入「动作时序标注」，[批量生成标注](docs/guide.md#批量生成动作标注)并在时间轴上[校对和导出 LeRobot 文件](docs/guide.md#校对与交付)。训练时可以[发布固定版本](docs/training.md)，用 [Python SDK](sdk/python/README.md) 按需读取。

<details>
<summary>查看工作流画布和标注校对界面</summary>

![工作流画布连接物品识别、动作时序标注和 SOP 匹配](docs/images/workflow-canvas.png)

![在同一时间轴校对相机画面、关节曲线和动作区间](docs/images/annotation-review.webp)

</details>

[使用指南](docs/guide.md) · [设备采集与录制格式](prd/hardware-api.md) · [REST API](prd/developer.md#quickstart)

## 源代码开发

本地开发直接运行 Go 网关和 Next.js 控制台。准备 Git、Go 1.25、Node.js 24、npm、Make、uv 和 Docker Compose。录制预览和相关测试还需要带 `libx264` 的 FFmpeg。

### 启动开发环境

```sh
git clone https://github.com/sunqirui1987/pi-las.git
cd pi-las
cp -n .env.example .env
chmod 600 .env
```

参照[配置模板](.env.example)编辑仓库根目录的 `.env`，将 `DATABASE_URL` 中的 `REPLACE_WITH_LOCAL_PASSWORD` 换成本地数据库密码，并设置 `ADMIN_PASSWORD`。首次启动可以留空七牛和模型配置。

```sh
make env
make run
```

`make env` 准备开发库、执行迁移并安装缺少的前端依赖。`make run` 在前台启动服务。用 `.env` 中的 `ADMIN_EMAIL` 和 `ADMIN_PASSWORD` 登录[开发工作台](http://127.0.0.1:3000/login)。日常启动只需 `make run`。

### 修改与验证

- **后端**从 [API 源码导航](api/README.md) 查找路由和业务实现。扩展算子见[工作节点开发](api/service/worknode/README.md)。
- **前端**从[页面路由](frontend/src/app) 进入[业务模块](frontend/src/features)，接口适配集中在 [adapters](frontend/src/adapters)。
- **提交前**运行 `make check`。涉及数据库时，将 `PILAS_TEST_DATABASE_URL` 指向本地 PostgreSQL，再运行 `make test-db`。

[开发指南](docs/development.md) · [真实链路验收](docs/development.md#真实链路验收) · [系统设计](prd/README.md)

---

[MIT 许可](LICENSE)

<sub>演示素材取自 lsalomme 的 <a href="deploy/README.md#公开测试数据">SO-101 录制</a>（<a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>），经剪辑、缩放和拼排，叠加实测曲线与动作标注。</sub>
