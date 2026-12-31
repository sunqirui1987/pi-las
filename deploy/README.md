# PI-LAS 单机部署

## 版本安装

在 Linux AMD64 主机安装 Docker、Docker Compose v2.30+、Bash 和 wget。仓库根目录的 [install.sh](../install.sh) 可直接执行。已有源码时运行 `bash install.sh`，只生成文件时运行 `bash install.sh --install-only`。也可在存放实例的父目录使用下面的命令，直接从仓库下载脚本。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

脚本会新建 `./pi-las/`，生成 `docker-compose.yml`、`.env` 和所需的挂载文件。默认拉取镜像并等待服务健康，随后从控制终端读取管理员资料。没有交互终端时，进入部署目录单独运行 `docker compose run --rm admin`。管理员密码由现有的交互命令读取。安装脚本无需克隆源码，也不会更改系统软件。

**选择镜像版本**时，在仓库根目录执行 `PILAS_VERSION=v1.2.3 bash install.sh`，请替换为 API 和 Web 均已发布的版本。也可设置为 `sha-<完整提交号>`。默认版本及配套部署文件已内嵌在仓库脚本里。指定其他版本时，脚本从对应 Git 修订下载部署文件，下载失败时清理临时目录，成功后再创建工作台目录。

**从 Release 下载并校验独立安装包**时，在空目录执行以下命令。版本附件已内嵌部署文件，镜像版本固定为该发布标签，无需额外设置 `PILAS_VERSION`。将 `v1.2.3` 换成 [Releases](https://github.com/sunqirui1987/pi-las/releases) 中的实际标签。两个文件必须来自同一次发布。核对校验结果和脚本内容后再执行安装。

```sh
version=v1.2.3
base="https://github.com/sunqirui1987/pi-las/releases/download/$version"
wget "$base/install.sh" "$base/install.sh.sha256"
sha256sum -c install.sh.sha256
less install.sh
```

```sh
bash install.sh --install-only
cd pi-las
docker compose up -d --wait
docker compose run --rm admin
```

`--install-only` 只生成文件。启动前可在 `.env` 中调整端口，或按下文在 `initial/` 中预配管理员。**保留 `.env` 的 `COMPOSE_PROJECT_NAME`**，它决定实例使用哪组容器和数据卷。脚本拒绝覆盖同名目录。拉取失败或启动中断时，在原目录执行 `docker compose up -d --wait` 重试。已有工作台按[更新、备份与恢复](#更新备份与恢复)升级。

## 从源码启动

安装 Docker Engine 或 Docker Desktop，使用 Docker Compose v2.30 或更新版本。在仓库根目录执行以下命令。宿主机无需安装 Python、Go、Node.js 或 PostgreSQL。

```sh
docker compose up -d
docker compose run --rm admin
```

第二条命令只在首次部署且没有预配管理员时执行。输入管理员邮箱和密码，密码至少 12 个字符、最多 72 字节，输入时不回显。打开 [PI-LAS 控制台](http://127.0.0.1:13000/login) 登录，在「平台管理」配置七牛存储和模型连接。重复设置不会覆盖已有管理员。

## 首次部署与再次启动

- **首次部署**会从[网关模板](docker/config.example.yaml)生成卷内的 `/config/config.yaml`，并写入实例专用的数据库连接和控制台原点。独立的初始化容器负责建表和登记算子。
- **预配管理员**时，先将 [initial/config.example.yaml](docker/initial/config.example.yaml) 复制为 `deploy/docker/initial/config.yaml`，填好 `admin.email`、`admin.name` 和 `admin.password`。只保留这个段，确保初始化容器的 UID 10001 可以读取，限制其他用户访问。首次执行 `docker compose up -d` 后即可登录，跳过交互命令。该文件只挂载到初始化容器，首次登录后可移除。若凭证不完整，修正后重新执行启动命令。
- **再次启动或重新部署**只执行 `docker compose up -d`。保留原项目名和卷。已有工作台跳过初始化，不再读取初始管理员资料。切换域名后使用原账号重新登录。
- **初始化中断**可在原卷上重新启动。已完成初始化的工作台缺失配置、数据库、凭证卷或密钥时会停止，请从同一份备份恢复。

| 常用操作       | 命令                                                              |
| -------------- | ----------------------------------------------------------------- |
| 启动           | `docker compose up -d`                                            |
| 停止并保留数据 | `docker compose down`                                             |
| 查看服务状态   | `docker compose ps -a`                                            |
| 排查启动失败   | `docker compose logs --tail=100 prepare postgres migrate api web` |

常驻服务是 PostgreSQL、Go 网关（含后台任务和 FFmpeg）及 Next.js 控制台。只有控制台监听宿主机回环端口，页面、`/internal/*`、`/v1/*`、`/device/v1/capture` 和 `/healthz` 共用一个原点。访问 [健康检查](http://127.0.0.1:13000/healthz) 应返回 HTTP 204。

- `prepare` 和 `migrate` 是一次性容器，显示 `Exited (0)` 属于正常情况。交互命令只校验已有数据库结构并创建缺失的管理员。
- 数据库、数据库凭证、网关配置和加密密钥分别保存在 Docker 命名卷中。初始管理员资料只在一次性容器的内存文件系统中与网关配置合并，数据库只保存密码摘要。**不要使用 `docker compose down -v`**，它会删除数据卷。
- 首次启动在本机架构上构建 `pi-las-api:local` 和 `pi-las-web:local`。基础镜像和 PostgreSQL 从 DaoCloud 按摘要拉取，Debian 系统包使用阿里云和清华大学镜像。Go 模块通过七牛和阿里云代理下载，前端使用 npmmirror。

## 使用预构建镜像

Linux AMD64 可直接使用 GitHub Actions 发布的镜像。保留对应版本的 `deploy/docker/` 目录，进入该目录后操作。在该目录的 `.env` 写入发布任务摘要中的两行，按实际仓库和已发布的标签替换示例。

```dotenv
PILAS_REGISTRY=ghcr.io/sunqirui1987/pi-las
PILAS_TAG=v1.0.0
```

私有镜像需先执行 `docker login ghcr.io`。不要将令牌写入 YAML 或镜像。

```sh
docker compose pull postgres api web
docker compose up -d
docker compose run --rm admin
```

## 远程访问

默认端口仅在服务器本机可用。临时访问时，在自己的电脑上执行以下命令，将 `user@server` 替换为 SSH 登录地址。保持连接，打开 [本机控制台](http://127.0.0.1:13000/login)。长期对外提供服务时使用下面的 HTTPS 配置。

```sh
ssh -N -L 13000:127.0.0.1:13000 user@server
```

## 自定义端口与 HTTPS

在执行 Compose 的目录中创建或编辑 `.env`。例如设置 `PILAS_PORT=13001`，浏览器地址随之变为 `http://127.0.0.1:13001/login`。默认也可使用同端口的 `localhost` 和反向代理提供的 HTTPS 域名，无需手动绑定。若只允许一个固定的 HTTPS 入口，可设 `PILAS_ORIGIN=https://las.example.com`，不含路径或尾斜线。修改后执行 `docker compose down` 和 `docker compose up -d` 使新配置生效。

将下列位置块放入宿主 Nginx 已配置证书的 HTTPS 虚拟主机。替换端口并保留浏览器的 Host、Origin 和 Sec-Fetch-Site。内层导出代理等待上限为 15 分钟。云端响应中断时可向相同目标重提导出，系统会逐个核验已有文件。

```nginx
location / {
    proxy_pass http://127.0.0.1:13000;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_read_timeout 920s;
    client_max_body_size 256m;
}
```

## 更新、备份与恢复

升级前暂停新任务、确认在途任务已结算。记录当前版本及自定义的 `.env` 设置，停止控制台与网关，将数据库和三份网关密钥备份到受保护的目录。请加密保存备份，另行备份七牛源对象和结果文件。

```sh
umask 077
backup=$(mktemp -d "$HOME/pilas-backup.XXXXXXXX")
docker compose stop web api
docker compose exec -T postgres pg_dump -U postgres -Fc pilas > "$backup/pilas.dump"
docker compose exec -T postgres pg_restore --list < "$backup/pilas.dump" >/dev/null
docker compose run --rm --no-deps -T --entrypoint tar prepare -C /keys -cf - . > "$backup/keys.tar"
tar -tf "$backup/keys.tar"
```

**更新代码或镜像**时，源码版切换到目标版本后运行 `docker compose build api web`。预构建版先核对新版本的部署文件。可在另一空目录用新版脚本执行 `--install-only`，比对并更新原目录的 Compose 文件、脚本和配置模板。保留原目录的 `.env` 和 `initial/`，只在原 `.env` 更新 `PILAS_TAG`，再执行 `docker compose pull api web`。通常只需执行 `docker compose up -d --wait`。发布包含增量结构迁移或新算子登记时，先备份并显式运行以下迁移工具。迁移保留业务数据并在原 schema 内改名归档已知废弃表。迁移失败时停止升级，保留原库并核对日志。

```sh
docker compose run --rm migrate migrate -config /config/config.yaml
docker compose up -d --wait
```

**恢复**时，选择全新的 Compose 项目和匹配的镜像版本。确保原实例已停止或更换端口，设置 `backup` 为备份目录。新卷自动生成数据库口令。先向空库恢复数据，再恢复原密钥，最后启动应用。以后管理该实例时保留同一 `-p` 参数。

```sh
docker compose -p pilas-restored up -d --wait postgres
docker compose -p pilas-restored exec -T postgres pg_restore --exit-on-error --single-transaction --no-owner -U pilas -d pilas < "$backup/pilas.dump"
docker compose -p pilas-restored run --rm --no-deps -T --entrypoint tar prepare -C /keys -xf - < "$backup/keys.tar"
docker compose -p pilas-restored up -d --wait
```

| 现象                        | 检查方法                                                                            |
| --------------------------- | ----------------------------------------------------------------------------------- |
| 登录返回 403 或无法保持登录 | 使用现代浏览器，确认代理保留原始主机名和同源请求头。切换域名后需重新登录。       |
| 无法读取配置或密钥          | 核对 UID、GID、挂载目录、权限及对应备份。不要删除密钥让系统重新生成。               |
| 网关启动失败                | 用日志区分数据库连接、结构检查、算子登记与密钥读取失败。先检查迁移退出码。          |
| 工作流中止                  | 按请求、运行、任务编号关联日志。`MODEL_RESULT_UNKNOWN` 需要核实原请求，不自动重发。 |

## 镜像发布

[Docker 工作流](../.github/workflows/docker.yml) 将通过验收的 Linux AMD64 镜像发布到 `ghcr.io/<owner>/<repo>-api` 和 `ghcr.io/<owner>/<repo>-web`。推送到 `main` 后使用 `sha-<完整提交号>`，推送 `v1.2.3` 或 `v1.2.3-rc.1` 一类标签时使用同名版本。发布使用内置 `GITHUB_TOKEN`，已有同名包时需给当前仓库授予写包权限。工作流不连接部署主机。

向仓库推送正式版本标签（例如 `v1.2.3`）后，工作流会在两份镜像都推送成功后创建 GitHub Release，附上同版本的安装脚本和 SHA-256 校验文件。带后缀的标签（例如 `v1.2.3-rc.1`）创建预发布版，按指定标签下载。主分支的提交镜像不更新稳定安装入口。已存在的 Release 只补充附件，不覆盖同名文件。首次使用前确认仓库允许工作流写入 Release 且两个 GHCR 包均可公开拉取。

安装脚本可在仓库根目录离线生成以供检查。使用主分支镜像时，需在对应提交的源码目录内打包，将示例版本号替换为 `sha-<完整提交号>`。以下命令不会发布版本，生成的脚本需要对应的镜像已发布才能实际启动。

```sh
python3 -m deploy.docker.package sunqirui1987/pi-las v1.2.3 > /tmp/pi-las-install.sh
bash -n /tmp/pi-las-install.sh
python3 -m unittest scripts.test_installer
```

## ROS 2 接收环境

源码构建的 API 镜像包含 Jazzy 与 rclpy。网关在容器内以普通用户派生订阅进程，配置使用 `ros2.runtime: native`。不要挂载 Docker 套接字。容器通过 HTTP 健康检查不代表现场网络已经支持 DDS 发现。发射器须与网关共享可用的 DDS 网络和域。跨宿主机部署应单独规划现场网络，不能仅转发控制台端口。联调命令和升级注意事项见[采集 API](../prd/hardware-api.md)。
