# 部署到七牛 LAS

<a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main" target="_blank" rel="noopener noreferrer" title="在新标签页打开七牛部署 · GitHub 上请按住 ⌘ 或 Ctrl 点击"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" width="172" alt="部署到七牛云"></a>

在 GitHub 上按住 ⌘（Mac）或 Ctrl（Windows / Linux）点击按钮，可在新标签页打开七牛控制台。确认后平台从公开的 `main` 分支固定一次提交，读取 [`.qiniu/deploy.yaml`](../../.qiniu/deploy.yaml)，直接构建并运行 PI-LAS。无需配置 Docker、GitHub Secrets 或模型密钥。

## 首次登录

1. 保留仓库 `sunqirui1987/pi-las`、分支 `main` 和默认配置路径。选择可联网的 Linux x86_64 或 ARM64 模板，使用普通用户，需要 Python 3.9+、curl 7.71+、tar、gzip 和 glibc 2.28+。建议至少 2 核、4 GiB 内存。在控制台核对资源和费用后确认。
2. 等待健康检查通过，复制应用的 **HTTPS 地址**。首次启动仅建立空工作台，公网不能注册管理员。
3. 连接部署实例的私有终端，使用运行 PI-LAS 的同一账号执行以下命令。

```sh
python3 ~/.pi-las/activate.py
```

4. 按提示填写应用地址（仅 `https://域名`）、管理员邮箱和初始密码。只在私有终端输入密码。网关重载后，访问该地址的 `/login`。在「平台管理」配置七牛存储和模型连接后即可使用自己的录制。实际模型调用和存储会产生相应费用。

## 运行与排查

- 构建使用[国内镜像](../../prd/technical-prd.md#部署目录与构建依赖)。Go 和 Node.js 从阿里云下载，备用源分别为南京大学和清华大学。PostgreSQL 使用 npmmirror 和腾讯云，FFmpeg 使用阿里云和清华大学的 PyPI 镜像。网络失败时查看日志中的来源和 curl 错误码。摘要不符时停止安装。
- 只对外开放 Next.js 的 `3000`。`/healthz` 经同源代理到回环地址上的 Go 网关，成功返回 `204`。网关运行任务队列并调用 FFmpeg。PostgreSQL 16 只监听私有 Unix 套接字。任一进程退出，启动脚本都会关闭其余进程。
- `~/.pi-las/` 保存当前实例的数据库、私有配置与密钥。普通重启复用这些文件。重复初始化不会改写管理员。登录遇到 `403` 时，核对浏览器地址和初始化时输入的原点，避免使用控制台管理页地址。
- Fork 后将按钮里的 `repo` 改成自己的 `所有者%2F仓库名`。部署只执行安装和启动命令，不创建测试账号或示例工作流。[CI](../../.github/workflows/qiniu.yml) 使用仓库内的 [Schema](../../.qiniu/deploy.schema.json)（[上游版本](https://github.com/qiniu/deployment/blob/5653ef7e4cf5081451a46646fc1bba58200f73b3/schemas/v1/deploy.schema.json)）校验配置，在独立目录运行[服务验收](../../scripts/verify_qiniu.py)。

## First login

Confirm the repository and branch in Qiniu LAS. Choose a network-enabled Linux template with a non-root user, Python 3.9+, curl, tar and gzip.

Once healthy, copy the public HTTPS origin. In the private terminal of the deployed instance, run `python3 ~/.pi-las/activate.py` as the deployment user. Enter the origin without a path, administrator email and password. Open `/login` after the gateway reloads. Configure storage and models in the workspace before running operators.
