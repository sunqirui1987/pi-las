# PI-LAS 单机部署

## 从源码启动

安装 Docker Engine 或 Docker Desktop，使用 Docker Compose v2.30 或更新版本。在仓库根目录执行以下命令。宿主机无需安装 Python、Go、Node.js 或 PostgreSQL。

```sh
docker compose up -d
docker compose run --rm admin
```

第二条命令只在首次部署时执行。输入管理员邮箱和密码，密码至少 12 个字符、最多 72 字节，输入时不回显。打开 [PI-LAS 控制台](http://127.0.0.1:13000/login) 登录，在「平台管理」配置七牛存储和模型连接。重复设置不会覆盖已有管理员。

| 常用操作       | 命令                                                              |
| -------------- | ----------------------------------------------------------------- |
| 启动           | `docker compose up -d`                                            |
| 停止并保留数据 | `docker compose down`                                             |
| 查看服务状态   | `docker compose ps -a`                                            |
| 排查启动失败   | `docker compose logs --tail=100 prepare postgres migrate api web` |

常驻服务是 PostgreSQL、Go 网关（含后台任务和 FFmpeg）及 Next.js 控制台。只有控制台监听宿主机回环端口，页面、`/internal/*`、`/v1/*` 和 `/healthz` 共用一个原点。访问 [健康检查](http://127.0.0.1:13000/healthz) 应返回 HTTP 204。

- `prepare` 离线生成数据库口令和网关配置。PostgreSQL 只在空卷上创建数据库和普通应用角色。数据库健康后，`migrate` 初始化工作台、登记算子，成功后才启动网关。两个一次性容器显示 `Exited (0)` 属于正常情况。失败时查看日志，修复后重跑启动命令。
- 数据库、数据库凭证、网关配置和加密密钥分别保存在 Docker 命名卷中。管理员密码只进入一次性容器的内存文件系统，数据库只保存密码摘要。**不要使用 `docker compose down -v`**，它会删除数据卷。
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
    client_max_body_size 8m;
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

**升级**时，源码版切换到目标版本后运行 `docker compose build api web`。预构建版修改标签并执行 `docker compose pull api web`。普通启动会跳过已完成的迁移，升级时显式运行以下命令检查结构和登记新算子。结构不匹配时停止升级，保留原库并恢复原版本。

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
