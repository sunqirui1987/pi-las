<p align="center">
  <img src="docs/images/pi-las.svg" width="232" alt="PI-LAS">
</p>

<p align="center">
  <strong>开源的机器人数据标注工作台</strong><br>
  从多机位视频中识别物品和动作，逐段校对，导出 LeRobot V3 数据集。
</p>

<p align="center">
  <a href="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml"><img src="https://github.com/sunqirui1987/pi-las/actions/workflows/docker.yml/badge.svg?branch=main" alt="CI · Docker"></a>
  <a href="https://app.codecov.io/gh/sunqirui1987/pi-las"><img src="https://codecov.io/gh/sunqirui1987/pi-las/branch/main/graph/badge.svg" alt="Codecov"></a>
  <a href="api/service/dataset/README.md"><img src="https://img.shields.io/badge/LeRobot-v3-087F8C" alt="LeRobot V3"></a>
  <a href="deploy/README.md"><img src="https://img.shields.io/badge/Self--hosted-Docker%20Compose-2186db?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-1676b6" alt="MIT"></a>
</p>

<p align="center">
  <a href="#快速部署">快速部署</a> ·
  <a href="#运行工作流">运行工作流</a> ·
  <a href="#算子广场">算子广场</a> ·
  <a href="prd/developer.md#quickstart">API</a> ·
  <a href="README.en.md">English</a>
</p>

[![PI-LAS 工作流画布，从输入数据集经过物品识别、动作标注和 SOP 匹配，生成输出数据集](docs/images/workflow-canvas.png)](docs/images/workflow-canvas.png)

**哪只夹爪在什么时候拿起了绿瓶？** 在[双臂清理桌面的视频](https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4#t=16,18)里，画面左侧的夹爪在第 **16–18 秒** 夹起绿色塑料瓶。对照[动作时间轴](api/service/operator/embodiedcaption/actiontimeline/examples/output.json)和 [SOP 匹配结果](api/service/operator/embodiedcaption/soptimeline/examples/output.json)，可以看到这次 `Pick` 对应的操作步骤。

## 快速部署

### 七牛云一键部署

<a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main" target="_blank" rel="noopener noreferrer" title="在新标签页打开七牛部署 · GitHub 上请按住 ⌘ 或 Ctrl 点击"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" width="172" alt="Deploy on Qiniu"></a>

在七牛云上一键部署 PI-LAS，包含控制台、Go 网关、后台任务和 PostgreSQL。已预配管理员时直接登录。否则在沙箱文件系统复制一次性设置码，按[首次登录指南](deploy/qiniu/README.md#首次登录)在网页创建管理员并登录，无需终端。

### Docker Compose 自托管

在仓库根目录运行，Docker 会自动构建镜像、初始化数据库并启动工作台。

```sh
docker compose up -d
docker compose run --rm admin  # 仅首次部署且未预配管理员时执行
```

可在首次部署前[填写私有管理员配置](deploy/README.md#首次部署与再次启动)，也可按第二条命令的提示设置邮箱和密码。然后登录[控制台](http://127.0.0.1:13000/login)。以后启动只需 `docker compose up -d`。

[自定义端口、预构建镜像与部署手册](deploy/README.md)

## 运行工作流

1. **接入录制。** 在平台管理中配置七牛 Kodo，选择包含 `meta/info.json` 的 LeRobot V3 目录。[登记数据集并预览录制](docs/guide.md#登记数据集并预览录制)。
2. **连接工作节点。** 在画布上依次连接输入数据集、交互物品识别、动作时序标注、候选 SOP 时序标注和输出数据集。选择机位，让下一步使用同一条录制的上游结果。
3. **批量运行。** 配置[视频模型](prd/developer.md#三个视频标注算子)后点击「运行全部」。在画布上查看每个节点的进度，失败时定位到具体录制和分段。
4. **校对并导出。** 对照原视频修改动作区间，另存为新数据集。原始录制保持不变，校对版可[导出到七牛云](docs/guide.md#校对与交付)或继续用作下一次工作流的输入。

[![共享工作流列表，卡片显示节点、连线和本人最近一次运行状态](docs/images/workflows.png)](docs/images/workflows.png)

[一次验收算子和工作流](docs/development.md#一次验收算子和工作流) · `make verify-operators` 调用真实服务，`make verify-operators-mock` 使用隔离测试库和模拟云服务。

## 算子广场

六个内置算子都可以单独调用，也可以在工作流中按需连接。下方链接直接打开示例结果，无需部署或调用模型。

[![算子广场提供六个算子的样片、参数说明、在线测试和 API 接入入口](docs/images/operators.png)](docs/images/operators.png)

- **数据准备** · [具身数据预检](api/service/operator/las/precheck/examples/output.json) · [视觉深度估计](api/service/operator/las/depth/examples/output.json)
- **视频标注** · [交互物品识别](api/service/operator/embodiedcaption/objectrecognition/examples/output.json) · [动作时序标注](api/service/operator/embodiedcaption/actiontimeline/examples/output.json) · [候选 SOP 时序标注](api/service/operator/embodiedcaption/soptimeline/examples/output.json)
- **标注复核** · [具身标注质检](api/service/operator/embodiedcaption/annotationquality/examples/action_timeline/output.json)

## 文档

[使用指南](docs/guide.md) · [API 接入](prd/developer.md) · [编写算子并接入工作流](api/service/worknode/README.md) · [本地开发](docs/development.md) · [MIT 许可](LICENSE)
