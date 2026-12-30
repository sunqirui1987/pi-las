# 部署到七牛 LAS

<a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main" target="_blank" rel="noopener noreferrer" title="在新标签页打开七牛部署 · GitHub 上请按住 ⌘ 或 Ctrl 点击"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" width="172" alt="部署到七牛云"></a>

在 GitHub 上按住 ⌘（Mac）或 Ctrl（Windows / Linux）点击按钮，可在新标签页打开七牛控制台。确认后平台从公开的 `main` 分支固定一次提交，读取 [`.qiniu/deploy.yaml`](../../.qiniu/deploy.yaml)，直接构建并运行 PI-LAS。无需配置 Docker、GitHub Secrets 或模型密钥。

**适合短期试用。** [七牛官方入口](https://developer.qiniu.com/las/13567/deployment-overview)使用按量计费的 LAS Sandbox，创建请求当前固定为 3600 秒，实际到期时间以控制台为准。实例销毁或重新部署可能丢失本机数据库、密钥和工作流。重要结果请在到期前导出。长期运行和备份恢复请用 [Docker Compose](../README.md)。

## 首次登录

1. 保留仓库 `sunqirui1987/pi-las`、分支 `main` 和默认配置路径。选择可联网的 Linux x86_64 或 ARM64 模板，使用普通用户，需要 Python 3.9+、curl 7.71+、tar、gzip 和 glibc 2.28+。建议至少 2 核、4 GiB 内存。在控制台核对资源和费用后确认。
2. 等待健康检查通过，复制应用的 **HTTPS 地址** 和实例 ID。首次启动仅建立空工作台，公网不能注册管理员。
3. 使用已认证的 [qshell](https://developer.qiniu.com/products/sandbox/sandbox-qshell/0-sandbox-qshell-sandbox) 连接该实例，替换下方 ID。在实例终端以部署用户执行第二条命令。

```sh
qshell sandbox connect sb-xxxxxxxxxxxx
python3 ~/.pi-las/activate.py
```

4. 按提示填写应用地址（仅 `https://域名`）、管理员邮箱和初始密码。只在私有终端输入密码。网关重载后，访问该地址的 `/login`。在「平台管理」配置七牛存储和模型连接后即可使用自己的录制。实际模型调用和存储会产生相应费用。

## 运行与排查

- 安装脚本校验工具包摘要，按 `go.sum` 和 `package-lock.json` 编译网关、迁移命令与控制台。下载失败时检查模板能否访问 Go、Node.js、npm、PyPI 软件源。安装阶段不读取个人开发配置。
- 只对外开放 Next.js 的 `3000`。`/healthz` 经同源代理到回环地址上的 Go 网关，成功返回 `204`。网关运行任务队列并调用 FFmpeg。PostgreSQL 16 只监听私有 Unix 套接字。任一进程退出，启动脚本都会关闭其余进程。
- `~/.pi-las/` 保存当前实例的数据库、私有配置与密钥。普通重启复用这些文件。重复初始化不会改写管理员。登录遇到 `403` 时，核对浏览器地址和初始化时输入的原点，避免使用控制台管理页地址。
- Fork 后将按钮里的 `repo` 改成自己的 `所有者%2F仓库名`。[GitHub Actions](../../.github/workflows/qiniu.yml) 使用固定版本的[官方 Schema](https://github.com/qiniu/deployment/blob/main/schemas/v1/deploy.schema.json) 校验配置，并在 Linux 上执行 `python3 deploy/qiniu/install.py` 和 `python3 deploy/qiniu/smoke.py`。测试使用临时数据库，不会创建云实例或调用模型。

## First login

Confirm the repository and branch in Qiniu LAS. Choose a network-enabled Linux template with a non-root user, Python 3.9+, curl, tar and gzip. LAS bills for the instance and currently requests a one-hour lifetime. Use [Docker Compose](../README.md) for durable deployments.

Once healthy, copy the public HTTPS origin and instance ID. Connect with `qshell sandbox connect <instance-id>`, then run `python3 ~/.pi-las/activate.py` as the deployment user. Enter the origin without a path, administrator email and password. Open `/login` after the gateway reloads. Configure storage and models in the workspace before running operators. Export results before the instance expires.
