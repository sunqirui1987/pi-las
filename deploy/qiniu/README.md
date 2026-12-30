# 部署到七牛 LAS

<a href="https://portal.qiniu.com/las/deployments/new?repo=sunqirui1987%2Fpi-las&amp;source=branch&amp;ref=main" target="_blank" rel="noopener noreferrer" title="在新标签页打开七牛部署 · GitHub 上请按住 ⌘ 或 Ctrl 点击"><img src="https://raw.githubusercontent.com/qiniu/deployment/main/assets/button.svg" width="172" alt="部署到七牛云"></a>

在 GitHub 上按住 ⌘（Mac）或 Ctrl（Windows / Linux）点击按钮，可在新标签页打开七牛控制台。确认后平台从公开的 `main` 分支固定一次提交，读取 [`.qiniu/deploy.yaml`](../../.qiniu/deploy.yaml)，直接构建并运行 PI-LAS。无需配置 Docker、GitHub Secrets 或模型密钥。

## 首次登录

1. 保留仓库 `sunqirui1987/pi-las`、分支 `main` 和默认配置路径。选择可联网的 Linux x86_64 或 ARM64 模板，使用普通用户，需要 Python 3.9+、curl 7.71+、tar、gzip 和 glibc 2.28+。建议至少 2 核、4 GiB 内存。在控制台核对资源和费用后确认。
2. 在「部署详情」点击「访问服务」，打开应用的登录页。已预配管理员或复用原工作台时直接登录。看到「设置管理员」时再执行下面两步，无需绑定域名或打开终端。
3. 在「部署详情 → 沙箱资源」点击沙箱 ID，选择「文件系统」。打开运行用户主目录下的 `PI-LAS-setup.txt`（默认模板为 `/home/user/PI-LAS-setup.txt`），复制其中的 32 位一次性设置码。请勿将设置码发给他人。
4. 回到应用登录页，粘贴设置码，填写管理员邮箱并两次输入密码（至少 12 个字符，最多 72 字节）。点击「创建管理员并登录」。创建成功后设置码失效，可以删除该文件。若浏览器没能自动进入工作台，刷新后用新账号登录。

在「平台管理」配置七牛存储和模型连接后即可使用自己的录制。实际模型调用和存储会产生相应费用。

## 首次部署与再次启动

首次启动会复制[七牛模板](config.example.yaml)，在 `~/.pi-las/config.yaml` 中写入实例专用的数据库连接。完成建表和算子登记后，普通启动不再执行初始化工具。网页设置管理员只向账号服务提交一次性设置码和账号资料。

若部署环境支持在**首次启动前**放入私有文件，可将[管理员配置样例](../docker/initial/config.example.yaml)复制到运行用户主目录的 `~/PI-LAS-config.yaml`，设置权限为 `0600`，填好邮箱、姓名和密码。该文件只包含 `admin` 段。初始化时临时合并配置，网关配置不保存管理员密码。资料缺失时启动会停止，修正后可重试。首次登录成功后可移除该私有文件。没有预置文件时使用上面的网页流程。

重启或重新部署保留整个 `~/.pi-las/`，同一份数据继续使用原账号和密钥。换到没有原持久化目录的新沙箱会创建新工作台。已有实例缺少配置或密钥时请先恢复备份。

## 运行与排查

- 构建使用[国内镜像](../../prd/technical-prd.md#部署目录与构建依赖)。Go 和 Node.js 从阿里云下载，备用源分别为南京大学和清华大学。PostgreSQL 使用 npmmirror 和腾讯云，FFmpeg 使用阿里云和清华大学的 PyPI 镜像。网络失败时查看日志中的来源和 curl 错误码。摘要不符时停止安装。
- 只对外开放 Next.js 的 `3000`。`/healthz` 经同源代理到回环地址上的 Go 网关，成功返回 `204`。网关运行任务队列并调用 FFmpeg。PostgreSQL 16 只监听私有 Unix 套接字。任一进程退出，启动脚本都会关闭其余进程。
- `~/.pi-las/` 保存当前实例的数据库、私有配置与密钥。普通重启复用这些文件。已有管理员时只显示普通登录，重启也不会重置账号。设置码无效时核对文件所属的沙箱。原点校验失败时直接打开应用 HTTPS 地址，使用支持 `Sec-Fetch-Site` 的浏览器。自定义反向代理须保留应用的 Host、Origin 和浏览器同源标记。
- Fork 后将按钮里的 `repo` 改成自己的 `所有者%2F仓库名`。部署只执行安装和启动命令，不创建测试账号或示例工作流。[CI](../../.github/workflows/qiniu.yml) 使用仓库内的 [Schema](../../.qiniu/deploy.schema.json)（[上游版本](https://github.com/qiniu/deployment/blob/5653ef7e4cf5081451a46646fc1bba58200f73b3/schemas/v1/deploy.schema.json)）校验配置，在独立目录运行[服务验收](../../scripts/verify_qiniu.py)。

## First login

Confirm the repository and branch in Qiniu LAS. Choose a network-enabled Linux template with a non-root user, Python 3.9+, curl, tar and gzip.

Open the application's HTTPS login page. Sign in directly if you already have an administrator. To configure one before the very first start, provide the private `~/PI-LAS-config.yaml` with only the [admin section](../docker/initial/config.example.yaml) and mode `0600`. Otherwise, follow the browser setup steps below.

In the deployment details, click the sandbox ID, select **File system**, and open `PI-LAS-setup.txt` in the runtime user's home directory (normally `/home/user`). Paste the private one-time code into the setup form, enter the administrator email and confirm the password (at least 12 characters, at most 72 bytes). Creating the administrator signs you in and invalidates the code. No terminal or domain binding is required. Configure storage and models in the workspace before running operators.
