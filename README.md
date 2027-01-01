<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<h2 align="center">开源具身智能数据管线 · Robotics Data Pipeline</h2>

<p align="center">
  把机器人多机位录制、关节状态和控制指令，变成带动作标注的训练数据。<br>
  在自托管工作台中编排 AI 标注与质检，导出 LeRobot V3，或用 Python SDK 按需读取。
</p>

<p align="center">
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="docs/guide.md">使用指南</a> ·
  <a href="sdk/python/README.md">Python SDK</a> ·
  <a href="prd/developer.md">REST API</a> ·
  <a href="README.en.md">English</a>
</p>

[![SO-101 将蓝色方块放入盒中，前置与腕部相机、四段动作标注和夹爪位置曲线同步回放](docs/images/so101-replay.webp)](docs/images/so101-replay.webp)

## 从采集到训练

**统一接入不同设备的录制。** 通过 [ROS 2 或设备 API](prd/hardware-api.md) 采集，也可以直接登记云端的 LeRobot V3、MCAP、DB3、ROS 1 bag 和 HDF5。按目录批量转换和处理，每个分区独立交付，单个分区失败不会阻塞整批数据。

### 在画布上编排批量标注

把物品识别、动作分段和标准操作步骤（SOP）匹配连成一条工作流。前置和腕部相机可以并行分析，再按同一条录制合并标注。先用一条录制调试节点，确认结果后，再把整套流程应用到多批数据。

[![工作流画布实拍，输入数据集依次经过交互物品识别、动作时序标注和候选 SOP 时序标注，输出数据集已发布](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

### 在同一条时间轴上复核

自动质检标出异常片段，给出画面证据和修改建议。点击动作区间即可回看原片，切换机位，逐帧对照关节轨迹和控制指令。校对结果另存为新数据集，方便团队对比和复用。

[![工作台的标注校对界面，同步显示相机画面、关节位置曲线、动作区间与文字描述](docs/images/annotation-review.webp)](docs/images/annotation-review.webp)

### 发布可复现的训练版本

合并数据集时按原始示范去重，保留不同来源的标注。同一条示范只进入训练集或验证集。发布时固定数据来源、划分和动作窗口，训练机通过 [Python SDK](sdk/python/README.md) 按需下载并缓存分片。也可以[导出 LeRobot V3](docs/guide.md#校对与交付)，用现有训练器直接读取。

<p align="center">
  <a href="docs/images/training-setup.webp"><img src="docs/images/training-setup.webp" width="62%" alt="训练配置，选择 LingBot-VLA 的 SO-101 双机位映射，设置 16 步动作窗口和 25% 验证比例"></a>
  <a href="docs/images/training-dedup.webp"><img src="docs/images/training-dedup.webp" width="36%" alt="重复示范预检，40 条输入中有 8 条重复，合并后保留 32 条"></a>
</p>

## 快速开始

在 Linux AMD64 服务器上安装 Docker、Docker Compose v2.30+、Bash 和 wget，执行以下命令。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

按提示创建管理员，登录[本机工作台](http://127.0.0.1:13000/login)。配置七牛 Kodo 录制来源后，[将输入直接连到输出](docs/guide.md#登记数据集并预览录制)即可跑通第一条管线，无需配置模型。远程访问见[部署手册](deploy/README.md#远程访问)。

[用 Python 在本地读取双机位样例](docs/guide.md#本地试读)，无需部署服务。

[源码开发](docs/development.md) · [扩展算子](api/service/worknode/README.md) · [系统设计](prd/README.md) · [MIT 许可](LICENSE)

<sub>演示素材取自 lsalomme 的 <a href="deploy/README.md#公开测试数据">SO-101 录制</a>（<a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>），经剪辑、缩放和拼排，叠加实测曲线与动作标注。</sub>
