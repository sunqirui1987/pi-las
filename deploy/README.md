# PI-LAS 单机部署

## 版本安装

在 Linux AMD64 主机安装 Docker、Docker Compose v2.30+、Bash 和 wget。仓库根目录的 [install.sh](../install.sh) 可直接执行。已有源码时运行 `bash install.sh`，只生成文件时运行 `bash install.sh --install-only`。也可在存放实例的父目录使用下面的命令，直接从仓库下载脚本。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

脚本会新建 `./pi-las/`，生成 `docker-compose.yml`、`.env` 和所需的挂载文件。默认拉取镜像并等待服务健康，随后从控制终端读取管理员资料。没有交互终端时，运行 `pi-las init-admin`。管理员密码由现有的交互命令读取。安装脚本无需克隆源码，也不会更改系统软件。

**选择镜像版本**时，在仓库根目录执行 `PILAS_VERSION=v1.2.3 bash install.sh`，请替换为 API 和 Web 均已发布的版本。也可设置为 `sha-<完整提交号>`。未指定时，仓库脚本每次通过 GitHub API 查询 main 分支最近成功的 Docker 推送工作流。镜像标签与公开部署文件共用同一提交。查询失败不回退到硬编码版本。下载失败清理临时目录，成功后再创建工作台目录。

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
./bin/pi-las start
./bin/pi-las init-admin
```

`--install-only` 只生成文件。启动前可在 `.env` 中调整端口，或按下文在 `initial/` 中预配管理员。**保留 `.env` 的 `COMPOSE_PROJECT_NAME`**，它决定实例使用哪组容器和数据卷。脚本拒绝覆盖同名目录。拉取失败或启动中断时，在实例目录执行 `./bin/pi-las startup-logs` 排查，用 `./bin/pi-las start` 重试。已有工作台按[更新、备份与恢复](#更新备份与恢复)升级。

## 命令行管理

在安装服务器执行 `pi-las` 打开编号菜单。也可直接执行 `pi-las 1` 或 `pi-las info`。停止、重启和升级在菜单中需要确认，直接指定这三个命令时立即执行。重装、卸载和删除在两种入口均需确认。请在操作前确认在途任务已结束。

| 编号 | 命令 | 作用 |
| --- | --- | --- |
| 1 | `pi-las info` | 查看登录地址、部署目录、当前版本、容器状态、最新发布及 main 提交 |
| 2 | `pi-las start` | 启动并等待健康 |
| 3 | `pi-las stop` | 停止应用和数据库，保留卷 |
| 4 | `pi-las restart` | 重启应用并等待健康 |
| 5 | `pi-las logs` | 查看最近 50 行网关日志 |
| 6 | `pi-las backup` | 在私有目录创建数据库快照、网关密钥归档和部署文件副本 |
| 7 | `pi-las upgrade` | 检查并升级到最新成功发布的版本 |
| 8 | `pi-las admin` | 恢复管理员登录邮箱和密码，无需原密码 |
| 9 | `pi-las config` | 只读列出运行中 API 容器的 config.yaml，隐藏数据库连接串和管理员凭证 |
| 10 | `pi-las init-admin` | 创建首位管理员，保留已有账号 |
| 11 | `pi-las test_data` | 下载并校验 [SO-101 测试数据](#公开测试数据)，上传录制，登记数据集并安装工作流 |
| 12 | `pi-las startup-logs` | 查看初始化、数据库、迁移、网关和控制台最近各 100 行日志 |
| 16 | `pi-las status` | 离线查看本实例的服务状态和监听端口 |
| 17 | `pi-las doctor` | 检查 Compose、数据库、控制台到网关的健康接口并显示当前文件系统空间 |
| 18 | `pi-las web-logs` | 查看最近 50 行控制台日志 |
| 19 | `pi-las stats` | 查看本实例容器的 CPU、内存和网络占用 |
| 20 | `pi-las backups` | 列出本地备份及大小，提示缺失的归档 |
| 21 | `pi-las reinstall` | 按当前版本和现有配置重建容器，保留已有卷并等待健康 |
| 22 | `pi-las uninstall` | 移除本实例容器和网络，保留部署文件、命令和卷，可用 `pi-las reinstall` 恢复 |
| 23 | `pi-las purge` 或 `pi-las delete` | 停机备份后删除实例容器、网络和四个持久卷 |
| 按名称 | `pi-las help` | 显示菜单并退出 |
| 0 | 在菜单中输入 `0` | 退出 |

**忘记管理员邮箱或密码时**，在有权限操作本实例 Docker 的服务器终端输入 `pi-las`，选择 8。只有一位启用管理员时，原邮箱可直接回车。有多位时必须指定原邮箱。输入新邮箱（回车保留现有邮箱），两次输入新密码，输入 `y` 确认。密码输入时不回显。空白密码或两次输入不一致时会提示原因，不更新账号。更新成功后旧会话失效。邮箱冲突、目标不唯一或输入无效时保留原登录信息。此命令不会创建账号或修改普通成员，成员管理仍在网页中完成。

恢复需要数据库就绪和带 `recover-admin` 的 API 镜像。首次安装使用 `pi-las init-admin`，已有管理员时它不修改登录信息。请严格限制服务器登录和 Docker 操作权限。

**删除实例数据前**，请确认没有在途任务，安全移走 `initial/config.yaml`（如有），在提示中输入完整项目名并再次确认。命令核对卷归属，停止应用并备份数据库、密钥和部署文件。备份检查失败会中止删除，请检查卷和备份，原卷完整时用 `pi-las start` 重新启动。删除保留部署目录、本地备份、镜像和远程对象。请将备份加密另存。需要空白重装时，删除成功后执行 `pi-las start`，再执行 `pi-las init-admin`。

正常安装时，root 用户的命令链接在 `/usr/local/bin`，普通用户在 `$HOME/.local/bin`，可用 `PILAS_BIN_DIR` 指定其他绝对路径。请确保该目录在 PATH 中。命令通过自身路径定位实例。多实例不会覆盖同名命令，请分别使用各实例的 `./bin/pi-las`。`--install-only` 只写实例文件，不创建全局链接。管理命令在 Linux 使用 `realpath`、`flock` 和 `tar`，查询和升级需要 wget。

已有安装脚本创建的实例，可在含 `.env` 和 `docker-compose.yml` 的目录中单独安装或刷新管理命令。此操作不重建容器。旧实例使用自动上传还需执行 `pi-las upgrade`，确保 API 镜像包含 `load-test-data`。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash -s -- --install-cli
pi-las info
```

配置外部 HTTPS 代理后，可在实例的 `.env` 添加 `PILAS_PUBLIC_URL=https://las.example.com` 以显示公网入口。此项只供面板展示，实际代理与原点校验见[自定义端口与 HTTPS](#自定义端口与-https)。

## 从源码启动

安装 Docker Engine 或 Docker Desktop，使用 Docker Compose v2.30 或更新版本。在仓库根目录执行以下命令。宿主机无需安装 Python、Go、Node.js 或 PostgreSQL。

```sh
docker compose up -d
docker compose run --rm admin
```

第二条命令只在首次部署且没有预配管理员时执行。输入管理员邮箱和密码，请使用独立的强密码，输入时不回显。打开 [PI-LAS 控制台](http://127.0.0.1:13000/login) 登录，在「平台管理」配置七牛存储和模型连接。重复设置不会覆盖已有管理员。

### 首次部署与再次启动

- **首次部署**会从[网关模板](docker/config.example.yaml)生成卷内的 `/config/config.yaml`，并写入实例专用的数据库连接和控制台原点。独立的初始化容器负责建表和登记算子。
- **预配管理员**时，先将 [initial/config.example.yaml](docker/initial/config.example.yaml) 复制为 `deploy/docker/initial/config.yaml`（脚本部署用实例内的 `initial/config.yaml`），填好 `admin.email`、`admin.name` 和 `admin.password`。只保留这个段，确保初始化容器的 UID 10001 可以读取，限制其他用户访问。首次执行 `docker compose up -d` 后即可登录，跳过交互命令。该文件只挂载到初始化容器，首次登录后可移除。若凭证不完整，修正后重新执行启动命令。
- **再次启动或重新部署**只执行 `docker compose up -d`。保留原项目名和卷。已有工作台跳过初始化，不再读取初始管理员资料。切换域名后使用原账号重新登录。
- **初始化中断**可在原卷上重新启动。已完成初始化的工作台缺失配置、数据库、凭证卷或密钥时会停止，请从同一份备份恢复。

常驻服务是 PostgreSQL、Go 网关（含后台任务和 FFmpeg）及 Next.js 控制台。只有控制台监听宿主机回环端口，页面、`/internal/*`、`/v1/*` 和 `/healthz` 共用一个原点。访问 [健康检查](http://127.0.0.1:13000/healthz) 应返回 HTTP 204。

- `prepare` 和 `migrate` 是一次性容器，显示 `Exited (0)` 属于正常情况。交互命令只校验已有数据库结构并创建缺失的管理员。
- 数据库、数据库凭证、网关配置和加密密钥分别保存在 Docker 命名卷中。网关私有状态目录的 `client-token.key` 和 `client-token.ready` 随密钥卷一起备份恢复，缺失密钥时不能解密工作台 API Key。初始管理员资料只在一次性容器的内存文件系统中与网关配置合并，数据库只保存密码摘要。**不要使用 `docker compose down -v`**，它会删除数据卷。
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

在执行 Compose 的目录中创建或编辑 `.env`。例如设置 `PILAS_PORT=13001`，浏览器地址随之变为 `http://127.0.0.1:13001/login`。默认也可使用同端口的 `localhost` 和反向代理提供的 HTTPS 域名，无需手动绑定。若只允许一个固定的 HTTPS 入口，可设 `PILAS_ORIGIN=https://las.example.com`，不含路径或尾斜线。脚本部署修改后执行 `pi-las start` 应用配置。源码 Compose 部署执行 `docker compose up -d`。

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

脚本部署的实例用 `pi-las backup` 创建备份，用 `pi-las backups` 查看备份。升级前请暂停新任务，确认在途任务已结算。首次升级到支持完整查看 API Key 的版本前，请先[刷新管理命令](#命令行管理)，以便校验新增的密钥。

备份会核对数据库快照和密钥卷。已有工作台首次升级前应有存储、模型和 LAS 三把密钥。升级后还须有 `client-token.key` 和 `client-token.ready`。恢复时使用同一批次的数据库和完整密钥目录，保留 `.volume` 与 `keys.ready`。不要删除就绪标记或重新生成密钥。

执行 `pi-las upgrade`。最新发布落后或与当前提交相同时不改动，历史分叉或无法核实版本时停止。升级前先下载同一提交的文件、校验 Compose 并拉取镜像。随后暂停 Web 和 API，在实例的 `backup.*` 目录备份数据库、网关密钥与旧部署文件。保留项目名、端口、原点、`initial/config.yaml` 和所有卷，安装器管理的 Compose 文件、公开脚本和模板会被更新。不要在这些文件内保存自定义配置。备份包含敏感材料，请及时加密并移至安全位置。远程对象需另行备份。

备份或迁移失败时，命令尝试恢复原部署并返回失败。迁移完成后如新服务未能启动，请检查 `pi-las startup-logs`，解决问题后执行 `pi-las start`。不要用旧镜像直接打开已迁移的数据库。

### 源码 Compose 部署的手动备份与升级

升级前暂停新任务、确认在途任务已结算。记录当前版本及自定义的 `.env` 设置，停止控制台与网关，将数据库和整个网关密钥目录备份到受保护的目录。请加密保存备份，另行备份七牛源对象和结果文件。

```sh
umask 077
backup=$(mktemp -d "$HOME/pilas-backup.XXXXXXXX")
docker compose stop web api
docker compose exec -T postgres pg_dump -U postgres -Fc pilas > "$backup/pilas.dump"
docker compose exec -T postgres pg_restore --list < "$backup/pilas.dump" >/dev/null
docker compose run --rm --no-deps -T --entrypoint tar prepare -C /keys -cf - . > "$backup/keys.tar"
tar -tf "$backup/keys.tar"
```

**源码版**在仓库根目录切换目标版本，停止应用并按上文备份后执行以下命令。

```sh
docker compose build api web
docker compose run --rm migrate migrate -config /config/config.yaml
docker compose up -d --wait
```

### 从备份恢复

选择全新的 Compose 项目和匹配的镜像版本。确保原实例已停止或更换端口，设置 `backup` 为备份目录。新卷自动生成数据库口令。先向空库恢复数据，再恢复原密钥，最后启动应用。以后管理该实例时保留同一 `-p` 参数。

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
```

## ROS 2 接收环境

源码构建的 API 镜像包含 Jazzy 与 rclpy。网关在容器内以普通用户派生订阅进程，配置使用 `ros2.runtime: native`。不要挂载 Docker 套接字。容器通过 HTTP 健康检查不代表现场网络已经支持 DDS 发现。发射器须与网关共享可用的 DDS 网络和域。跨宿主机部署应单独规划现场网络，不能仅转发控制台端口。联调命令和升级注意事项见[采集 API](../prd/hardware-api.md)。

## 公开测试数据

在「平台管理 → 存储管理」启用录制来源，确保七牛凭证能列举、查看和新增对象。服务器需安装 Python 3，建议预留 600 MiB 空间。

```sh
pi-las test_data
```

1. 命令从 GitHub Releases 下载 SO-101 样例，校验压缩包并解压到实例的 `test_data/`。已有目录会保留并核验录制文件。若文件损坏，请移走该目录后重试。
2. 按提示输入工作台成员邮箱和密码。只有一个录制来源时自动选用，有多个时按编号选择。命令将 72 个文件上传到该桶的 `<授权前缀>/test_data/` 下。授权前缀已经是 `test_data/` 或以 `/test_data/` 结尾时直接使用该目录。相同文件会跳过，同名内容不同时停止，不覆盖。中断后重新运行即可补齐。
3. 命令逐个校验并登记 4 个短片和 4 个完整数据集，安装 11 条来自 `api/cmd/load-test-data/workflows.json` 的工作流。下载目录里的工作流文件不参与导入。重复执行复用相同目录和画布。同名不同内容会停止，请先重命名需要保留的副本。
4. 使用与导入命令同版本的网关。在「工作流」按输出清单选择数据集，预检后确认外发。导入本身不运行算子。源码环境下载后可执行 `make load-test-data` 导入。

**仅下载到本地**可在源码根目录执行 `make test_data`，或[直接下载 ZIP（约 244 MiB）](https://github.com/sunqirui1987/pi-las/releases/download/test-data-v1/pi-las-test-data-v1.zip)并[核对 SHA-256](https://github.com/sunqirui1987/pi-las/releases/download/test-data-v1/pi-las-test-data-v1.zip.sha256)。这两种方式无需账号或存储配置。打开 `test_data/preview.jpg` 可查看四项任务。

4 个完整目录各含 8 条双视角录制，另 4 个目录为对应任务截取的 8 秒片段。源数据来自 lsalomme 发布的 [方块入盒](https://huggingface.co/datasets/lsalomme/so101-d1v2-cube-pick-place)、[开耳机盒](https://huggingface.co/datasets/lsalomme/so101-d2v1-case-open)、[放笔](https://huggingface.co/datasets/lsalomme/so101-d3v1-pen-cup) 和 [推盒](https://huggingface.co/datasets/lsalomme/so101-d4v1-push-box)，采用 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)。各目录的 `source.json` 记录来源和处理信息，视频已转码，片段与完整录制有重叠。

| 工作流 | 运行时选择的输入 |
| --- | --- |
| 01–05 | 依次选方块、开盒、放笔、推盒、方块的 8 秒片段，模型节点指定 `bytedance/doubao-seed-2-1-pro`。请配置支持该模型的连接，或将节点中的模型 ID 改为已授权的视频模型 |
| 06–08 | 开盒、放笔、推盒片段。需启用 LAS，上传、下载和 LAS 外发均使用已配置的 HTTPS S3 区域端点。浏览器预览可单独填写 HTTP 或 HTTPS 访问域名。运行时按需签发正面短片的限时链接 |
| 09 | 主输入选完整方块录制，`d3` 选完整放笔录制 |
| 10 | 主输入选完整开盒录制，`d4` 选完整推盒录制 |
| 11 | 主输入选完整方块录制，`d3`、`d2`、`d4` 分别选完整放笔、开盒、推盒录制 |
