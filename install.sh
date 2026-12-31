#!/usr/bin/env bash
# PI-LAS 仓库安装入口。可直接运行，也可通过 wget 管道执行，无需本地源码。
set -euo pipefail

# check_docker 在创建目录前确认宿主支持预构建镜像，仅读取 Docker 服务信息。
check_docker() {
    local version platform
    version=$(docker compose version --short)
    if [[ ! $version =~ ^v?([0-9]+)\.([0-9]+) ]]; then
        echo '无法识别 Docker Compose 版本，请使用 v2.30 或更高版本。' >&2
        return 1
    fi
    if (( BASH_REMATCH[1] < 2 || (BASH_REMATCH[1] == 2 && BASH_REMATCH[2] < 30) )); then
        echo '需要 Docker Compose v2.30 或更高版本。' >&2
        return 1
    fi
    platform=$(docker info --format '{{.OSType}}/{{.Architecture}}')
    if [[ $platform != linux/x86_64 && $platform != linux/amd64 ]]; then
        echo '预构建镜像需要 Linux AMD64 Docker 服务。其他架构请从源码构建。' >&2
        return 1
    fi
}

# install_pilas 只创建当前目录下的新实例。失败时保留配置和卷，便于原地重试。
install_pilas() (
    if [[ $# -gt 1 || ( $# -eq 1 && $1 != --install-only ) ]]; then
        echo '用法：bash install.sh [--install-only]' >&2
        return 2
    fi
    if [[ -e ./pi-las || -L ./pi-las ]]; then
        echo '当前目录已有 pi-las，未修改任何文件。请在原部署目录使用 docker compose 管理实例。' >&2
        return 1
    fi
    if [[ $# -eq 0 ]]; then
        check_docker
    fi

    # 外层目录仅部署者可访问。内部公开文件和 initial 挂载点须允许容器用户读取。
    umask 022
    local staging
    staging=$(mktemp -d ./pi-las.install.XXXXXXXX)
    # 仅清理本次创建的临时目录。下载未完成时，不留下会阻止重试的 pi-las 目录。
    trap 'rm -rf -- "$staging"' EXIT
    (
        cd "$staging"
        mkdir initial
        write_release_files
    )
    # 为工作台单独命名，避免复用同一 Docker 主机上其他部署的容器和数据卷。
    local project_id
    project_id=$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')
    if [[ ${#project_id} -ne 16 ]]; then
        echo '无法生成独立的 Compose 项目名。' >&2
        return 1
    fi
    printf 'COMPOSE_PROJECT_NAME=pi-las-%s\n' "$project_id" >> "$staging/.env"
    # 保证下载期间出现的同名目录也不会被替换。不同平台的 mv 对目录目标行为不同。
    mkdir -m 700 ./pi-las
    mv "$staging"/.env "$staging"/* ./pi-las/
    rmdir "$staging"
    trap - EXIT
    cd ./pi-las
    printf '已生成 %s/docker-compose.yml\n' "$PWD"
    echo '手动启动或重试：进入该目录，执行 docker compose up -d --wait，再执行 docker compose run --rm admin 创建首位管理员。'
    if [[ $# -eq 1 ]]; then
        return 0
    fi

    # 仅使用本次安装的 Compose 文件与版本，避免调用者的同名变量改变目标项目。
    unset COMPOSE_FILE COMPOSE_PROJECT_NAME COMPOSE_ENV_FILES COMPOSE_DISABLE_ENV_FILE COMPOSE_PROFILES
    unset PILAS_REGISTRY PILAS_TAG PILAS_PORT PILAS_ORIGIN
    docker compose pull postgres api web
    docker compose up -d --wait --wait-timeout 180
    echo 'PI-LAS 已启动：http://127.0.0.1:13000/login'
    # wget 管道占用标准输入。仅从控制终端交互读取，密码由现有 admin 命令处理。
    if [[ -t 1 ]] && ( : </dev/tty ) 2>/dev/null; then
        docker compose run --rm admin </dev/tty
    else
        echo '未连接交互终端，请在部署目录执行 docker compose run --rm admin。'
    fi
)

# write_release_files 准备与镜像匹配的公开部署文件和版本配置。
write_release_files() {
    local repository version revision base name target attempt result
    repository=sunqirui1987/pi-las
    # 仅在确认同一提交的两个镜像都可拉取后才更新默认版本。
    local pinned=sha-2d218074d88fbd327fed6604ec37ac21d31e719e
    version=${PILAS_VERSION:-$pinned}
    if [[ $version =~ ^sha-[0-9a-f]{40}$ ]]; then
        revision=${version#sha-}
    elif [[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]]; then
        revision=$version
    else
        echo 'PILAS_VERSION 必须是已发布的版本标签或 sha- 加完整提交号。' >&2
        return 1
    fi
    printf 'PILAS_REGISTRY=ghcr.io/%s\nPILAS_TAG=%s\n' "$repository" "$version" > .env
    if [[ $version == "$pinned" ]]; then
        write_pinned_files
        return 0
    fi
    base="https://raw.githubusercontent.com/$repository/$revision/deploy/docker"
    printf '正在下载 PI-LAS %s 的部署文件。\n' "$version"
    for name in compose.yaml config.example.yaml init-db.sql prepare.sh admin.sh initial/config.example.yaml; do
        target=$name
        if [[ $name == compose.yaml ]]; then
            target=docker-compose.yml
        fi
        # wget 对部分 TLS 连接中断会直接返回 4，重新连接最多两次，保留证书校验。
        for attempt in 1 2 3; do
            if wget -nv -T 20 -t 1 -O "$target" "$base/$name"; then
                break
            else
                result=$?
            fi
            if [[ $result != 4 || $attempt == 3 ]]; then
                printf '无法下载部署文件：%s\n' "$name" >&2
                return "$result"
            fi
            printf '网络中断，正在重试 %s。\n' "$name" >&2
            sleep "$attempt"
        done
        if [[ ! -s $target ]]; then
            printf '部署文件为空：%s\n' "$name" >&2
            return 1
        fi
    done
}

# write_pinned_files 由默认镜像对应提交的 deploy/docker 公开文件生成。
# 默认安装只需下载本脚本，不再逐次请求 GitHub。更新默认版本时须同步重新生成。
write_pinned_files() {
    cat > docker-compose.yml <<'PILAS_FILE'
# 单机部署。仅控制台对宿主回环地址开放端口。
name: pi-las
x-postgres: &postgres docker.m.daocloud.io/library/postgres:16@sha256:f1c3376c26f2609ab9f29f71f824103fe2fcd8ee0346485cb6122a4f93df6f94
x-backend: &backend
  image: ${PILAS_REGISTRY:-pi-las}-api:${PILAS_TAG:-local}
  user: "10001:10001"
  depends_on:
    postgres:
      condition: service_healthy
  read_only: true
  cap_drop: [ALL]
  security_opt: ["no-new-privileges:true"]
  tmpfs:
    - /tmp:mode=1777,size=512m
  networks: [backend]

services:
  prepare:
    image: *postgres
    network_mode: none
    read_only: true
    cap_drop: [ALL]
    cap_add: [CHOWN, DAC_OVERRIDE, FOWNER]
    security_opt: ["no-new-privileges:true"]
    entrypoint: ["sh", "/prepare.sh"]
    environment:
      PILAS_PORT: ${PILAS_PORT:-13000}
      PILAS_ORIGIN: ${PILAS_ORIGIN:-}
    volumes:
      - ./prepare.sh:/prepare.sh:ro
      - ./config.example.yaml:/config.example.yaml:ro
      - postgres-data:/var/lib/postgresql/data:ro
      - database-secrets:/credentials
      - gateway-config:/config
      - gateway-keys:/keys

  postgres:
    image: *postgres
    depends_on:
      prepare:
        condition: service_completed_successfully
    restart: unless-stopped
    environment:
      POSTGRES_PASSWORD_FILE: /run/secrets/postgres_password
    volumes:
      - database-secrets:/run/secrets:ro
      - postgres-data:/var/lib/postgresql/data
      - ./init-db.sql:/docker-entrypoint-initdb.d/10-pilas.sql:ro
    networks: [backend]
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", "pilas"]
      interval: 3s
      timeout: 3s
      retries: 30

  migrate:
    <<: *backend
    command:
      - sh
      - -ec
      - |
        if [ -f /config/initialized ]; then
          exit 0
        fi
        test -f /config/initializing
        test -x /initial
        if [ -e /initial/config.yaml ]; then
          if [ ! -f /initial/config.yaml ] || [ ! -r /initial/config.yaml ] || [ -L /initial/config.yaml ]; then
            echo "请确认初始配置是 UID 10001 可读的普通文件" >&2
            exit 1
          fi
          umask 077
          cat /config/config.yaml /initial/config.yaml > /tmp/first.yaml
          migrate -require-admin -config /tmp/first.yaml
        else
          migrate -config /config/config.yaml
        fi
        mv /config/initializing /config/initialized
    volumes:
      - ./initial:/initial:ro
      - gateway-config:/config

  admin:
    <<: *backend
    profiles: [tools]
    command: ["sh", "/admin.sh"]
    volumes:
      - ./admin.sh:/admin.sh:ro
      - gateway-config:/config:ro

  api:
    <<: *backend
    command: ["server", "-config", "/config/config.yaml"]
    depends_on:
      postgres:
        condition: service_healthy
      migrate:
        condition: service_completed_successfully
    restart: unless-stopped
    stop_grace_period: 40s
    networks: [backend, console]
    volumes:
      - gateway-config:/config:ro
      - gateway-keys:/config/config.yaml.state
    healthcheck:
      test: ["CMD", "curl", "--fail", "--silent", "--max-time", "3", "http://127.0.0.1:8080/healthz"]
      interval: 10s
      timeout: 5s
      start_period: 10s
      retries: 5

  web:
    image: ${PILAS_REGISTRY:-pi-las}-web:${PILAS_TAG:-local}
    restart: unless-stopped
    depends_on:
      api:
        condition: service_healthy
    ports:
      - "127.0.0.1:${PILAS_PORT:-13000}:3000"
    networks: [console]
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    healthcheck:
      test: ["CMD", "node", "-e", "fetch('http://127.0.0.1:3000/healthz').then(r => process.exit(r.status === 204 ? 0 : 1))"]
      interval: 15s
      timeout: 5s
      start_period: 10s
      retries: 5

networks:
  backend:
  console:

volumes:
  postgres-data:
  database-secrets:
  gateway-config:
  gateway-keys:
PILAS_FILE
    cat > config.example.yaml <<'PILAS_FILE'
# 仅在首次创建网关配置时复制。数据库连接和控制台原点由部署脚本写入。
listen_address: "0.0.0.0:8080"
task_queue:
  concurrency: 4
PILAS_FILE
    cat > init-db.sql <<'PILAS_FILE'
-- 仅在官方 PostgreSQL 镜像首次初始化空卷时执行。业务表全部由 Go 迁移命令管理。
\set ON_ERROR_STOP on
\set app_password `cat /run/secrets/app_password`
CREATE ROLE pilas LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD :'app_password';
CREATE DATABASE pilas OWNER pilas;
PILAS_FILE
    cat > prepare.sh <<'PILAS_FILE'
#!/bin/sh
# 离线准备数据库凭证和网关配置。持久卷不完整时停止，避免更换已有数据库的口令。
set -eu
umask 077

# 只允许安全的原点字符进入 YAML，完整原点规则仍由网关校验。
origin=${PILAS_ORIGIN:-http://127.0.0.1:$PILAS_PORT}
case "$origin" in
    *[!a-zA-Z0-9.:/-]*)
        echo "请检查 PILAS_ORIGIN 和 PILAS_PORT" >&2
        exit 1
        ;;
esac
# 只有空卷可以进入首次部署。初始化中断时沿用已生成的文件与原数据库。
if [ -f /config/initialized ]; then
    if [ ! -f "$PGDATA/PG_VERSION" ] || [ ! -f /credentials/ready ] ||
       [ ! -s /config/config.yaml ] || [ ! -f /keys/.volume ] ||
       [ -e /config/initializing ]; then
        echo "已有工作台缺少数据库、配置、凭证或密钥卷，请检查备份" >&2
        exit 1
    fi
elif [ ! -f /config/initializing ]; then
    if [ -e "$PGDATA/PG_VERSION" ] || [ -e /credentials/ready ] ||
       [ -e /config/config.yaml ] || [ -e /keys/.volume ]; then
        echo "已有持久化数据缺少初始化标记，请检查备份" >&2
        exit 1
    fi
    touch /config/initializing
    chown 10001:10001 /config/initializing
elif [ -f "$PGDATA/PG_VERSION" ] && {
    [ ! -f /credentials/ready ] || [ ! -s /config/config.yaml ] || [ ! -f /keys/.volume ]
}; then
    echo "首次初始化所需文件不完整，请检查备份" >&2
    exit 1
fi

# 首次生成两个独立随机口令，PostgreSQL 降权后仍需读取初始化文件。
if [ ! -f /credentials/ready ]; then
    for file in postgres_password app_password; do
        password=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
        test "${#password}" = 48
        printf '%s\n' "$password" > "/credentials/$file"
        chown postgres:postgres "/credentials/$file"
    done
    touch /credentials/ready
fi
test -s /credentials/postgres_password
password=$(cat /credentials/app_password)
test "${#password}" = 48

# 普通启动不重写配置。显式更改入口时只更新部署管理的原点，保留其他字段。
if [ -f /config/config.yaml ]; then
    if ! grep -Fxq "console_origin: \"$origin\"" /config/config.yaml; then
        grep -q '^console_origin:' /config/config.yaml
        sed "s|^console_origin:.*|console_origin: \"$origin\"|" /config/config.yaml > /config/config.tmp
        chown 10001:10001 /config/config.tmp
        mv /config/config.tmp /config/config.yaml
    fi
    exit 0
fi

# 网关只读配置，密钥目录由网关用户独占。原子替换避免中断留下半份 YAML。
mkdir -p /config/config.yaml.state
chown 10001:10001 /config /keys
chmod 700 /config /keys
# 首次迁移成功后，即使网关还没来得及生成密钥，也能辨认原来的卷。
touch /keys/.volume
chown 10001:10001 /keys/.volume
cat /config.example.yaml > /config/config.tmp
cat >> /config/config.tmp <<EOF_CONFIG
database_url: "postgres://pilas:$password@postgres:5432/pilas?sslmode=disable"
console_origin: "$origin"
EOF_CONFIG
chown 10001:10001 /config/config.tmp
mv /config/config.tmp /config/config.yaml
PILAS_FILE
    cat > admin.sh <<'PILAS_FILE'
#!/bin/sh
# 仅在一次性容器内收集首位管理员信息。临时 YAML 随容器的 tmpfs 一起销毁。
set -eu
umask 077
printf '管理员邮箱 / Email: '
IFS= read -r email
if [ -t 0 ]; then
    trap 'stty echo' EXIT
    trap 'exit 1' HUP INT TERM
    stty -echo
fi
printf '密码 / Password (min 12 characters, max 72 bytes): '
IFS= read -r password
printf '\n确认密码 / Repeat password: '
IFS= read -r confirmation
printf '\n'
if [ -t 0 ]; then
    stty echo
    trap - EXIT HUP INT TERM
fi
if [ -z "$email" ] || [ -z "$password" ] || [ "$password" != "$confirmation" ]; then
    echo '请填写邮箱并两次输入相同的密码 / Check email and password confirmation.' >&2
    exit 1
fi

# 输入逐行读取，拒绝控制字符，用两个单引号转义 YAML 单引号。
if printf '%s' "$email$password" | LC_ALL=C grep -q '[[:cntrl:]]'; then
    echo '输入包含控制字符 / Invalid control character.' >&2
    exit 1
fi
{
    cat /config/config.yaml
    printf "admin:\n  name: Admin\n  email: '%s'\n  password: '%s'\n" \
        "$(printf '%s' "$email" | sed "s/'/''/g")" \
        "$(printf '%s' "$password" | sed "s/'/''/g")"
} > /tmp/admin.yaml
# 成功时只显示登录提示，失败时保留迁移编号和诊断信息。
if ! migrate -admin-only -config /tmp/admin.yaml 2>/tmp/migrate.log; then
    cat /tmp/migrate.log >&2
    echo '请检查邮箱、密码要求及上方错误信息。 / Check the error, email and password requirements.' >&2
    exit 1
fi
echo '管理员已就绪，已有账号和密码保持不变。 / Administrator ready. Existing credentials are unchanged.'
PILAS_FILE
    cat > initial/config.example.yaml <<'PILAS_FILE'
# 可选。复制为同目录下的 config.yaml，填写首位管理员，仅在首次部署时使用。
admin:
  email: ""
  name: ""
  password: ""
PILAS_FILE
}

# 完整接收脚本后才进入安装步骤，避免管道中断时执行未完成的命令。
{
    install_pilas "$@"
}
