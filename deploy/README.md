# PI-LAS 单机部署

网关和 Next.js 控制台各运行一个容器，PostgreSQL 16 独立持久化。只有控制台绑定宿主回环端口。网页、`/internal/*`、客户接口 `/v1/*` 和 `/healthz` 共用一个原点。网关内置执行队列和 FFmpeg，启动时只读检查结构与算子登记。单机示例使用 4 个执行器，可在私有配置的 `task_queue.concurrency` 中调整（1 至 64）。

准备 Docker Engine 或 Docker Desktop、Compose v2（已用 2.30 验证）和 Python 3.9+。Python 只用标准库生成配置及执行测试。下文命令均在 `deploy/` 目录执行。`compose.dev.yaml` 仅供仓库根目录的 `make pg` 使用。

## 1. 创建私有配置

首次部署选择一个未占用的端口。下面的示例与开发控制台端口分开。

```sh
cd deploy
python3 init.py --email admin@example.com --port 13000
docker compose config --quiet
```

将邮箱换成实际管理员邮箱。公网部署时在**首次执行**命令末尾加 `--origin https://las.example.com`，原点要与浏览器完全一致，不带尾斜线。主机只监听 `127.0.0.1`，公网入口由宿主机反向代理提供 HTTPS。

- `.env` 记录宿主 UID、GID 和端口，供 Compose 插值。`private/config.yaml` 是网关唯一配置，包含随机生成的首位管理员口令。用本机安全编辑器读取并保存口令，不要粘贴到 CI 或日志。
- `private/` 和 `private/config.yaml.state/` 权限为 `0700`，配置文件为 `0600`。数据库的两个口令文件仅单文件挂载进 PostgreSQL，由降权后的数据库进程读取。不要开放父目录。应用使用独立的非超级用户 `pilas`。容器默认使用初始化者 UID，root 初始化时使用 10001。
- 初始化拒绝覆盖已有文件。改端口时同步修改 `.env` 和 YAML 中的 `console_origin`。如采用 HTTPS 原点，变更内部转发端口时只需同步代理和 `.env`。
- 首次迁移成功并妥善保存管理员登录信息后，删除 YAML 尾部的整个 `admin` 段。重跑迁移不会重置密码。更改 YAML 后重建网关以重新挂载文件。

## 2. 任选一种镜像来源

### 从源码构建

需要完整检出仓库。保留初始化生成的 `.env`，本地构建前移除其中的 `PILAS_REGISTRY` 和 `PILAS_TAG`（如有）。在本机架构上构建，第一次需要访问 Docker Hub、Debian、Go 和 npm 软件源。无需宿主安装 Go 或 Node。

```sh
docker compose -f compose.yaml -f compose.build.yaml build api web
```

本地镜像为 `pi-las-api:local` 和 `pi-las-web:local`。不要把私有配置、用户录制或本地依赖放进前端 `public/`。

### 拉取 GitHub Actions 已发布的镜像

在 Linux AMD64 上，可只保留对应版本的 `deploy/` 目录。先确认目标仓库的 Docker 工作流发布成功。把该次运行摘要的两行追加到 `.env`，保留已有 UID、GID、端口。以下是格式示例，版本号必须换成**实际发布的标签**。

```dotenv
PILAS_REGISTRY=ghcr.io/sunqirui1987/pi-las
PILAS_TAG=v1.0.0
```

私有镜像需要有读包权限的账号执行 `docker login ghcr.io`。Fork 仓库使用对应小写路径。不要将令牌写进 YAML 或镜像。

```sh
docker compose config --images
docker compose pull postgres api web
```

## 3. 初始化并启动

```sh
docker compose up -d --wait postgres
docker compose run --rm migrate
docker compose up -d --wait api web
docker compose ps
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:13000/healthz
```

逐步执行，上一步失败时先排查。健康检查应返回 `204`，表示控制台可以访问已通过启动检查的网关。用配置中的邮箱和口令登录 <http://127.0.0.1:13000/login>，使用 HTTPS 时请从配置的外部域名登录。登录后检查算子广场，再在平台管理配置七牛录制来源、结果存储和所需模型连接。服务健康与外部服务可用性分别验证。

### 已有 HTTPS 入口

将下列位置块放入宿主 Nginx 已配置证书的 HTTPS 虚拟主机。替换端口并保留浏览器的原始 Origin。内层导出代理等待上限为 15 分钟。云端响应中断时可向相同目标重提导出，系统会逐个核验已有文件。

```nginx
location / {
    proxy_pass http://127.0.0.1:13000;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_read_timeout 920s;
    client_max_body_size 8m;
}
```

## 4. 更新、备份与恢复

- 日常排查用 `docker compose logs --tail=100 api web postgres`。停止用 `docker compose down`。**不要在工作台使用 `down -v`**，该命令会移除 PostgreSQL 卷。
- 升级前暂停新任务、确认在途任务已结算。记录当前版本，停止网页与网关，备份数据库和私有目录。备份包含密钥与账号资料，放到权限受控、加密的独立位置。另行备份七牛源对象和结果文件。

```sh
umask 077
backup=$(mktemp -d "$HOME/pilas-backup.XXXXXXXX")
docker compose stop web api
docker compose exec -T postgres pg_dump -U postgres -Fc pilas > "$backup/pilas.dump"
docker compose exec -T postgres pg_restore --list < "$backup/pilas.dump" >/dev/null
tar -czf "$backup/runtime.tar.gz" .env private
```

- 拉取新标签或重新构建后，执行 `docker compose run --rm migrate`，成功再 `docker compose up -d --wait --force-recreate api web`。数据库卷仅在空卷首启执行 `init-db.sql` 创建应用角色与数据库。业务表由 Go 迁移命令管理。已有结构不兼容时会拒绝写入，应保留原库并恢复原版本，再单独评审数据升级。不要用重新初始化来修复结构错误。
- 恢复时使用**空的新部署目录、全新的 Compose 项目和匹配的镜像版本**。先恢复 `runtime.tar.gz`，不要重新运行 `init.py`。确保配置、UID 和目录权限匹配，尤其是 `config.yaml.state` 内三份密钥。启动新项目的数据库后，向空的 `pilas` 库执行以下命令。先停止旧入口以免端口冲突。后续管理该实例时保留同一 `-p` 参数。

```sh
docker compose -p pilas-restored up -d --wait postgres
docker compose -p pilas-restored exec -T postgres pg_restore --exit-on-error --single-transaction --no-owner -U pilas -d pilas < "$backup/pilas.dump"
docker compose -p pilas-restored run --rm migrate
docker compose -p pilas-restored up -d --wait api web
```

| 现象 | 检查方法 |
| --- | --- |
| 登录返回 403 或无法保持登录 | 核对浏览器原点、HTTPS、端口和 Cookie。`localhost` 与 `127.0.0.1` 是不同原点。 |
| 无法读取配置或密钥 | 核对 UID、GID、挂载目录、权限及对应备份。不要删除密钥让系统重新生成。 |
| 网关启动失败 | 用日志区分数据库连接、结构检查、算子登记与密钥读取失败。先检查迁移退出码。 |
| 工作流中止 | 按请求、运行、任务编号关联日志。`MODEL_RESULT_UNKNOWN` 需要核实原请求，不自动重发。 |

## 5. GitHub Actions 与本地验收

[Docker 工作流](../.github/workflows/docker.yml) 使用 GitHub 托管的 Linux AMD64 runner。PR 和手动运行做全量检查、构建与容器测试。推送到 `main` 后发布 `sha-<完整提交号>`，推送 `v1.2.3` 或 `v1.2.3-rc.1` 一类标签时发布同名版本。两个镜像使用相同版本，分别为 `ghcr.io/<owner>/<repo>-api` 和 `ghcr.io/<owner>/<repo>-web`。工作流不连接部署主机。只有推送发布作业申请 `packages: write`，使用内置 `GITHUB_TOKEN`，无需平台凭证或云密钥。已有同名包时需给当前仓库授予写包权限。

在仓库根目录可复现镜像测试。脚本使用随机项目、临时配置和新数据库卷。它验证重复迁移、同源登录、跨原点拒绝、客户接口鉴权、算子清单和视频编码，再重建网关、备份并恢复到空卷，确认原会话和三份密钥仍可用。脚本仅清理本次临时项目。模型和七牛不参与测试。

```sh
docker compose -f deploy/compose.yaml -f deploy/compose.build.yaml build api web
python3 deploy/smoke.py
```
