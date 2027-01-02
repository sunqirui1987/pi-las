# PI-LAS 单机部署

## 版本安装

在 Linux AMD64 主机安装 Docker、Docker Compose v2.30+、Bash 和 wget。仓库根目录的 [install.sh](../install.sh) 可直接执行。已有源码时运行 `bash install.sh`，只生成文件时运行 `bash install.sh --install-only`。也可在存放实例的父目录使用下面的命令，直接从仓库下载脚本。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash
```

脚本会新建 `./pi-las/`，生成 `docker-compose.yml`、`.env` 和所需的挂载文件。默认拉取镜像并等待服务健康，随后从控制终端读取管理员资料。没有交互终端时，运行 `pi-las passwd`。管理员密码由现有的交互命令读取。安装脚本无需克隆源码，也不会更改系统软件。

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
./bin/pi-las passwd
```

`--install-only` 只生成文件。启动前可在 `.env` 中调整端口，或按下文在 `initial/` 中预配管理员。**保留 `.env` 的 `COMPOSE_PROJECT_NAME`**，它决定实例使用哪组容器和数据卷。脚本拒绝覆盖同名目录。拉取失败或启动中断时，在实例目录执行 `docker compose logs` 排查，用 `./bin/pi-las start` 重试。已有工作台按[更新、备份与恢复](#更新备份与恢复)升级。

## 命令行管理

直接执行 `pi-las` 显示以下命令。停止、重启或升级前，请暂停新任务并确认在途任务已经结束。

| 命令 | 作用 |
| --- | --- |
| `pi-las info` | 查看入口、部署目录、版本和容器状态 |
| `pi-las start` | 启动并等待服务健康 |
| `pi-las restart` | 重启 Web 和 API |
| `pi-las stop` | 停止 Web、API 和 PostgreSQL，保留数据卷 |
| `pi-las upgrade` | [备份并升级](#更新备份与恢复)到 main 分支最新成功发布的版本 |
| `pi-las passwd` | 交互选择创建首位管理员或重设已有管理员邮箱和密码 |
| `pi-las env` | 以管理员身份同步实例 `.env` 的[平台连接配置](../docs/development.md#从-env-同步平台配置) |
| `pi-las testdata` | 补齐七牛[公开实录](#公开测试数据)，回放并登记双路采集 |
| `pi-las demo` | 运行全部工作流、训练发布与 ACT 验证 |
| `pi-las cleandata` | 只清空数据集、工作流、算子任务和训练记录 |

`passwd` 的首次创建不会改动已有账号。重设只针对启用的管理员，多位管理员时须填写原邮箱。确认更新后该账号的全部登录失效。限制服务器和 Docker 的操作权限。

`env`、`testdata` 和 `demo` 需要本版 API 容器及宿主机 uv，下载样例还需要 Python 3。工具从实例镜像读取，SDK 与网关使用同一版本。`env` 通过一次性容器验证管理员并同步平台连接，保留部署数据库、端口和首位管理员。演示登录和训练取数使用 Compose 发布的回环端口，限制为单一外部 HTTPS 原点的部署可能会拒绝本机登录。检查日志请在实例目录执行 `docker compose logs`。

正常安装时，root 用户的命令链接在 `/usr/local/bin`，普通用户在 `$HOME/.local/bin`，可用 `PILAS_BIN_DIR` 指定其他绝对路径。请确保该目录在 PATH 中。命令通过自身路径定位实例。多实例不会覆盖同名命令，请分别使用各实例的 `./bin/pi-las`。`--install-only` 只写实例文件，不创建全局链接。管理命令在 Linux 使用 `realpath`、`flock` 和 `tar`，查询和升级需要 wget。

如果旧实例的命令列表中没有 `upgrade`，请进入 `pi-las info` 显示的实例目录，执行以下命令刷新管理工具。此操作不重建容器。

```sh
wget -O- https://raw.githubusercontent.com/sunqirui1987/pi-las/refs/heads/main/install.sh | bash -s -- --install-cli
./bin/pi-las
```

配置外部 HTTPS 代理后，可在实例的 `.env` 添加 `PILAS_PUBLIC_URL=https://las.example.com` 以显示公网入口。此项只供面板展示，实际代理与原点校验见[自定义端口与 HTTPS](#自定义端口与-https)。

### 清理业务数据

在交互终端执行 `pi-las cleandata`，核对实例目录和项目名，输入 `cleandata` 确认，直接回车取消。多实例部署可用目标目录的 `./bin/pi-las cleandata`。**清空后无法撤销**，按需先做[备份](#更新备份与恢复)。

命令只清理当前工作台的数据集和标注、工作流和运行历史、算子任务、训练记录及这些资源的回执。设备和 ROS 2 采集记录仍可重新登记。账号、会话、API Key、平台连接、算子定义、网关密钥、配置文件和七牛对象均保留。

数据库需要在线。管理容器使用本版 API 镜像，无需停服或重新初始化。存在排队或运行中的相关任务时，命令会中止，待任务结束后再执行。已有部署须同时更新管理命令和 API 镜像。

## 从源码启动

安装 Docker Engine 或 Docker Desktop，使用 Docker Compose v2.30 或更新版本。在仓库根目录执行以下命令。宿主机无需安装 Python、Go、Node.js 或 PostgreSQL。

```sh
docker compose up -d
docker compose run --rm admin
```

第二条命令只在首次部署且没有预配管理员时执行。输入管理员邮箱和密码，请使用独立的强密码，输入时不回显。打开 [PI-LAS 控制台](http://127.0.0.1:13000/login) 登录，在「平台管理」配置七牛存储和模型连接。重复设置不会覆盖已有管理员。

### 首次部署与再次启动

- **首次部署**会从[网关模板](docker/config.example.yaml)生成卷内的 `/config/config.yaml`，并写入实例专用的数据库连接和控制台原点。独立的初始化容器负责建表和登记算子。
- **语言标注开关**保存在 `gateway-config` 卷内的 `/config/config.toml`。将 `[annotation]` 下的 `generate_plan_memory` 改为 `false` 并重启 API 即可停用新的计划和记忆生成。默认值为 `true`，初始化程序只补缺失文件。升级和恢复时保留此文件。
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

暂停新任务，确认在途任务已结算、数据库在线后，执行 `pi-las upgrade`。多实例部署请在目标实例目录执行 `./bin/pi-las upgrade`。旧实例如缺少该命令，可先[刷新管理命令](#命令行管理)，也可在实例目录执行 `bash /path/to/install.sh --upgrade`。

遇到 GitHub API 限流，命令会显示服务器时区的配额恢复时间。请等到该时间后再重试，原服务保持在线。

升级自动创建备份。仅需备份时，在实例目录使用已核对的安装脚本执行 `bash /path/to/install.sh --backup`。

**升级到工作台通用 API Key 时**，迁移移除录制和训练版本的旧 Key 关联，保留录制进度和发布清单。当前工作台任一有效 Key 均可访问这些资源。已有客户 JWT 在到期或撤销前仍可用。新 Key 默认 90 天，创建时可设置有效期。训练机使用短 Key 前请升级到 [Python SDK 0.6.1](../sdk/python/README.md)。反向代理需保留 `Authorization` 请求头。

备份会核对数据库快照和密钥卷。已有工作台首次升级前应有存储、模型和 LAS 三把密钥。升级后还须有 `client-token.key` 和 `client-token.ready`。恢复时使用同一批次的数据库和完整密钥目录，保留 `.volume` 与 `keys.ready`。不要删除就绪标记或重新生成密钥。

`pi-las upgrade` 以 `pi-las info` 中的「最新发布」为目标。最新发布落后或与当前提交相同时不改动，历史分叉或无法核实版本时停止。升级前先下载同一提交的文件、校验 Compose 并拉取镜像。随后暂停 Web 和 API，在实例的 `backup.*` 目录备份数据库、网关密钥与旧部署文件。保留项目名、端口、原点、`initial/config.yaml` 和所有卷，安装器管理的 Compose 文件、公开脚本和模板会被更新。不要在这些文件内保存自定义配置。备份包含敏感材料，请及时加密并移至安全位置。远程对象需另行备份。

备份或迁移失败时，命令尝试恢复原部署并返回失败。迁移完成后如新服务未能启动，请检查 `docker compose logs`，解决问题后执行 `pi-las start`。不要用旧镜像直接打开已迁移的数据库。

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

GitHub 托管运行器从 Docker Hub 拉取固定摘要的基础镜像，容器验收前单独拉取 PostgreSQL，失败时最多重试两次。源码部署与安装版仍默认从 DaoCloud 拉取相同摘要。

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

在已启动的实例执行。请为 Python 依赖、视频和临时训练导出预留数 GB 磁盘空间。

```sh
pi-las env
pi-las testdata
pi-las demo
```

1. `env` 经管理员身份验证同步连接。确认录制授权可列举、查看和新增对象，结果存储只有一个启用根。
2. `testdata` 按发布清单核对七牛 72 个实录对象，下载发布包补传缺件，同名不同内容时停止。登记 8 个数据集与 11 条工作流，通过设备 API 和 ROS 2 DDS 回放两段实录，合并登记为 `testdata`。已核实的对象和采集结果可复用。导入进程验证管理员，不影响网页登录。`testdata` 与 `demo` 都会创建或复用名为 `testdata` 的工作台 API Key，供上传和训练取数使用，命令退出后保留。
3. `demo` 使用独立的登录 JWT，结束时只撤销本次登录。它从七牛回读实录，执行 11 条工作流，向配置的视频模型和 LAS 发送样本与标注。核对运行回执和动作主轨后发布采集、子任务和完整录制三个版本。
4. 通过 SDK 回读，核验 LeRobot 导出一致性并训练 ACT。报告在 `data/e2e/<运行编号>/report.jsonl`，详见[真实链路验收](../docs/development.md#真实链路验收)。

仅需离线查看时，可[直接下载 ZIP（约 244 MiB）](https://github.com/sunqirui1987/pi-las/releases/download/test-data-v1/pi-las-test-data-v1.zip)并[核对 SHA-256](https://github.com/sunqirui1987/pi-las/releases/download/test-data-v1/pi-las-test-data-v1.zip.sha256)。解包后打开 `test_data/preview.jpg` 可查看四项任务。

4 个完整目录各含 8 条双视角录制，另 4 个目录为对应任务截取的 8 秒片段。源数据来自 lsalomme 发布的 [方块入盒](https://huggingface.co/datasets/lsalomme/so101-d1v2-cube-pick-place)、[开耳机盒](https://huggingface.co/datasets/lsalomme/so101-d2v1-case-open)、[放笔](https://huggingface.co/datasets/lsalomme/so101-d3v1-pen-cup) 和 [推盒](https://huggingface.co/datasets/lsalomme/so101-d4v1-push-box)，采用 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)。各目录的 `source.json` 记录来源和处理信息，视频已转码，片段与完整录制有重叠。

| 工作流 | 运行时选择的输入 |
| --- | --- |
| 01–05 | 依次选方块、开盒、放笔、推盒、方块的 8 秒片段，模型节点指定 `bytedance/doubao-seed-2-1-pro`。请配置支持该模型的连接，或将节点中的模型 ID 改为已授权的视频模型 |
| 06–08 | 开盒、放笔、推盒片段。需启用 LAS，上传、下载和 LAS 外发均使用已配置的 HTTPS S3 区域端点。浏览器预览可单独填写 HTTP 或 HTTPS 访问域名。运行时按需签发正面短片的限时链接 |
| 09 | 主输入选完整方块录制，`d3` 选完整放笔录制 |
| 10 | 主输入选完整开盒录制，`d4` 选完整推盒录制 |
| 11 | 主输入选完整方块录制，`d3`、`d2`、`d4` 分别选完整放笔、开盒、推盒录制 |
