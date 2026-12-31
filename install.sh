#!/usr/bin/env bash
# PI-LAS 仓库安装入口。可直接运行，也可通过 wget 管道执行，无需本地源码。
set -euo pipefail

# check_docker 在创建目录前确认宿主支持预构建镜像，仅读取 Docker 服务信息。
check_docker() {
    local version major minor platform
    if ! command -v docker >/dev/null; then
        echo '未找到 docker 命令，请先安装 Docker 和 Docker Compose 插件（v2.30 或更高版本）。' >&2
        return 1
    fi
    # 插件未加载时，Docker 主命令会把 --short 当作自己的参数，掩盖真正的错误。
    if ! version=$(docker compose version); then
        echo '请安装或启用 Docker Compose 插件（v2.30 或更高版本），确认 docker compose version 可用后重试。' >&2
        return 1
    fi
    version=${version#Docker Compose version }
    if [[ ! $version =~ ^v?([0-9]+)\.([0-9]+)(\.[0-9]+)?([-+][0-9a-zA-Z.+-]+)?$ ]]; then
        echo '无法识别 Docker Compose 版本，请使用 v2.30 或更高版本。' >&2
        return 1
    fi
    major=$((10#${BASH_REMATCH[1]}))
    minor=$((10#${BASH_REMATCH[2]}))
    if (( major < 2 || (major == 2 && minor < 30) )); then
        echo '需要 Docker Compose v2.30 或更高版本。' >&2
        return 1
    fi
    platform=$(docker info --format '{{.OSType}}/{{.Architecture}}')
    if [[ $platform != linux/x86_64 && $platform != linux/amd64 ]]; then
        echo '预构建镜像需要 Linux AMD64 Docker 服务。其他架构请从源码构建。' >&2
        return 1
    fi
}

# install_pilas 区分下载样例、刷新管理命令和新建实例，已有实例不重复安装。
install_pilas() (
    if [[ $# -eq 1 && $1 == --download-test-data ]]; then
        download_test_data
        return
    fi
    if [[ $# -eq 1 && $1 == --install-cli ]]; then
        check_instance
        write_command
        link_command
        return
    fi
    if [[ $# -gt 1 || ( $# -eq 1 && $1 != --install-only ) ]]; then
        echo '用法：bash install.sh [--install-only | --install-cli | --download-test-data]' >&2
        return 2
    fi
    if [[ -e ./pi-las || -L ./pi-las ]]; then
        echo '当前目录已有 pi-las，未修改任何文件。若为已安装的实例，请进入原部署目录执行 ./bin/pi-las。' >&2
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
    # 首次拉取或启动失败时，实例目录也要保留可独立运行的诊断与重试入口。
    write_command
    echo '在实例目录用 ./bin/pi-las start 启动或重试，失败时查看 ./bin/pi-las startup-logs。'
    if [[ $# -eq 1 ]]; then
        echo '首次启动后可用 ./bin/pi-las init-admin 创建首位管理员。'
        return 0
    fi

    # 仅使用本次安装的 Compose 文件与版本，避免调用者的同名变量改变目标项目。
    clean_environment
    docker compose pull postgres api web
    ./bin/pi-las start
    link_command
    check_instance
    echo 'PI-LAS 已启动：http://127.0.0.1:13000/login'
    # wget 管道占用标准输入。仅从控制终端交互读取，密码由现有 admin 命令处理。
    if [[ -t 1 ]] && ( : </dev/tty ) 2>/dev/null; then
        ./bin/pi-las init-admin </dev/tty
    else
        echo '未连接交互终端，请在实例目录执行 ./bin/pi-las init-admin 创建首位管理员。'
    fi
    show_panel
)

# clean_environment 保证命令只操作当前实例的项目和端口。
clean_environment() {
    unset COMPOSE_FILE COMPOSE_PROJECT_NAME COMPOSE_ENV_FILES COMPOSE_DISABLE_ENV_FILE COMPOSE_PROFILES
    unset PILAS_REGISTRY PILAS_TAG PILAS_PORT PILAS_ORIGIN PILAS_VERSION
}

# latest_release 只接受主分支推送触发且完整成功的 Docker 发布记录。
latest_release() {
    local response url pattern
    url="https://api.github.com/repos/$repository/actions/workflows/docker.yml/runs?branch=main&event=push&status=success&per_page=1"
    pattern='"head_sha"[[:space:]]*:[[:space:]]*"([0-9a-f]{40})"'
    if ! response=$(wget -q -T 20 -t 3 -O- "$url") || [[ ! $response =~ $pattern ]]; then
        echo '无法确定最新发布版本，请检查 GitHub API 访问、限流和 Docker 发布状态。' >&2
        return 1
    fi
    printf 'sha-%s\n' "${BASH_REMATCH[1]}"
}

# main_revision 只读取提交号，用于提示源码与镜像的发布进度。
main_revision() {
    local revision
    revision=$(wget -q -T 10 -t 2 -O- --header='Accept: application/vnd.github.sha' \
        "https://api.github.com/repos/$repository/commits/main") || return 1
    [[ $revision =~ ^[0-9a-f]{40}$ ]] || return 1
    printf 'sha-%s\n' "$revision"
}

# download_release 将所有公开文件绑定到同一修订，完全下载后才允许切换。
download_release() {
    local version=$1 revision base name target attempt result
    if [[ $version =~ ^sha-[0-9a-f]{40}$ ]]; then
        revision=${version#sha-}
    elif [[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]]; then
        revision=$version
    else
        echo 'PILAS_VERSION 必须是已发布的版本标签或 sha- 加完整提交号。' >&2
        return 1
    fi
    printf 'PILAS_REGISTRY=ghcr.io/%s\nPILAS_TAG=%s\n' "$repository" "$version" > .env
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

# check_instance 严格读取安装器管理的字段，禁止把 .env 当成 shell 脚本执行。
check_instance() {
    if [[ ! -f .env || ! -f docker-compose.yml || ! -d initial || -L initial ]]; then
        echo '请在 PI-LAS 实例目录中安装管理命令。' >&2
        return 1
    fi
    current=$(sed -n 's/^PILAS_TAG=//p' .env)
    project=$(sed -n 's/^COMPOSE_PROJECT_NAME=//p' .env)
    if [[ ! $project =~ ^pi-las-[0-9a-f]{16}$ || ! $current =~ ^(sha-[0-9a-f]{40}|v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?)$ ]]; then
        echo '请检查 .env 的项目名和版本。' >&2
        return 1
    fi
}

# instance_info 网络不可用时仍可查看本地版本、监听地址及容器健康状态。
instance_info() {
    local latest source
    show_access
    printf '实例目录：%s\n项目名：%s\n当前版本：%s\n' "$PWD" "$project" "$current"
    docker compose ps -a --format 'table {{.Service}}\t{{.Status}}\t{{.Ports}}'
    if latest=$(latest_release); then
        printf '最新发布：%s\n' "$latest"
    fi
    if source=$(main_revision); then
        printf 'main 源码：%s\n' "$source"
    else
        echo '无法读取 main 源码版本。' >&2
    fi
}

# compare_release 以提交祖先关系拒绝倒退、分叉和无法确认的升级。
compare_release() {
    local url response pattern
    url="https://api.github.com/repos/$repository/compare/${current#sha-}...${1#sha-}?per_page=1"
    pattern='"status"[[:space:]]*:[[:space:]]*"(ahead|behind|identical|diverged)"'
    if ! response=$(wget -q -T 20 -t 3 -O- "$url") || [[ ! $response =~ $pattern ]]; then
        echo '无法核对版本先后，未修改实例。' >&2
        return 1
    fi
    printf '%s\n' "${BASH_REMATCH[1]}"
}

# copy_release 只替换安装器拥有的文件，绝不覆盖 initial/config.yaml 或其他私有文件。
copy_release() {
    local source=$1 target=$2 file
    for file in docker-compose.yml config.example.yaml init-db.sql prepare.sh admin.sh initial/config.example.yaml .env; do
        if [[ -L "$source/$file" || -L "$target/$file" || -d "$target/$file" ]]; then
            printf '部署文件类型异常：%s\n' "$file" >&2
            return 1
        fi
        cp -p "$source/$file" "$target/$file" || return 1
    done
}

# prepare_backup 仅对部署者开放备份目录，保留原部署文件用于故障恢复。
prepare_backup() {
    backup=$(mktemp -d "$PWD/backup.XXXXXXXX")
    mkdir "$backup/initial"
    copy_release . "$backup"
    printf '本次备份：%s\n' "$backup"
}

# verify_gateway_keys 按同一快照的令牌表结构核验归档，防止密钥和标记同时丢失时误判为首次升级。
verify_gateway_keys() {
    local archive=$1 schema=$2 entries name size
    local -a keys=(kodo.key model-connection.key las-connection.key)
    local -a markers=(.volume keys.ready)
    entries=$(tar -tf "$archive") || return 1
    if [[ $schema != *"CREATE TABLE public.pilas_client_tokens ("* ]]; then
        return 1
    fi
    if [[ $schema == *"secret_cipher bytea"* || $entries == *"./client-token."* ]]; then
        keys+=(client-token.key)
        markers+=(client-token.ready)
    fi
    for name in "${markers[@]}" "${keys[@]}"; do
        grep -Fxq "./$name" <<< "$entries" || return 1
    done
    # 只统计密钥长度，内容不进入 shell 变量、日志或命令行。
    for name in "${keys[@]}"; do
        size=$(tar -xOf "$archive" "./$name" | wc -c) || return 1
        if (( size != 32 )); then
            return 1
        fi
    done
}

# backup_instance 使用 PostgreSQL 一致性快照和只读密钥归档，不导出七牛对象。
backup_instance() {
    local backup=$1 schema
    docker compose exec -T postgres pg_dump -U postgres -Fc pilas > "$backup/pilas.dump"
    schema=$(docker compose exec -T postgres pg_restore --schema-only --table=pilas_client_tokens -f - < "$backup/pilas.dump")
    docker compose run --rm --no-deps -T --entrypoint tar prepare -C /keys -cf - . > "$backup/keys.tar"
    if ! verify_gateway_keys "$backup/keys.tar" "$schema"; then
        echo '无法核实令牌表结构、网关密钥或就绪标记，操作中止。' >&2
        return 1
    fi
}

# switch_release 切换前已完成镜像拉取。事务提交后禁止用旧服务打开新结构。
switch_release() (
    local staging=$1 backup
    prepare_backup
    # 失败时先保留主错误，再尝试恢复应用。仅迁移成功之前使用旧版。
    trap 'restore_release "$backup" "$?"' EXIT
    docker compose stop web api
    backup_instance "$backup"
    copy_release "$staging" .
    docker compose run --rm --no-deps -T migrate migrate -config /config/config.yaml
    trap - EXIT
    if ! docker compose up -d --wait --wait-timeout 180; then
        echo '迁移已成功，保留新版。请用 pi-las startup-logs 排查，再执行 pi-las start 重试。' >&2
        return 1
    fi
)

# restore_release 只恢复部署文件和运行进程，不回灌数据库、不删除持久卷。
restore_release() {
    local backup=$1 result=$2
    echo '升级中断，正在恢复原部署。' >&2
    if ! copy_release "$backup" . || ! docker compose up -d --wait --wait-timeout 180; then
        printf '恢复失败，请检查实例日志与备份 %s。\n' "$backup" >&2
    fi
    return "$result"
}

# lock_instance 串行执行运维写操作，锁随命令进程退出释放。
lock_instance() {
    exec 9< .
    if ! flock -n 9; then
        echo '无法获得实例锁，请确认已安装 flock 且其他管理操作已结束。' >&2
        return 1
    fi
}

# upgrade_instance 每次重新解析最新发布，拉取成功前保持原服务在线。
upgrade_instance() (
    local latest relation staging source
    check_docker
    latest=$(latest_release)
    printf '当前版本：%s\n最新发布：%s\n' "$current" "$latest"
    if source=$(main_revision) && [[ $source != "$latest" ]]; then
        printf 'main 源码为 %s，尚无对应的成功发布记录。\n' "$source"
    fi
    if [[ $current == "$latest" ]]; then
        echo '已是最新发布版本。'
        return 0
    fi
    relation=$(compare_release "$latest")
    case $relation in
        behind|identical)
            echo '当前实例已包含最新发布，不降级。'
            return 0
            ;;
        diverged)
            echo '版本历史已分叉，未修改实例。' >&2
            return 1
            ;;
    esac
    umask 022
    staging=$(mktemp -d "$PWD/.upgrade.XXXXXXXX")
    trap 'rm -rf -- "$staging"' EXIT
    (
        cd "$staging"
        mkdir initial
        download_release "$latest"
        # 沿用实例的项目名、端口、原点和其他自定义变量，不继承本地构建镜像前缀。
        sed -e '/^PILAS_TAG=/d' -e '/^PILAS_REGISTRY=/d' ../.env >> .env
        docker compose config --quiet
        docker compose pull postgres api web
    )
    switch_release "$staging"
    printf '升级成功：%s\n' "$latest"
)

# show_access 只显示公开入口与实际回环地址，绝不打印凭证或完整环境。
show_access() {
    local port public
    port=$(sed -n 's/^PILAS_PORT=//p' .env)
    public=$(sed -n 's/^PILAS_PUBLIC_URL=//p' .env)
    if [[ $public =~ ^https://[A-Za-z0-9.-]+(:[0-9]+)?$ ]]; then
        printf '公网登录：%s/login\n' "$public"
    fi
    if [[ ${port:-13000} =~ ^[0-9]+$ ]]; then
        printf '本机登录：http://127.0.0.1:%s/login\n' "${port:-13000}"
    fi
}

# confirm_action 所有高影响动作默认取消，直接命令与菜单使用相同提示。
confirm_action() {
    local reply
    printf '%s 继续？[y/N] ' "$1"
    if ! IFS= read -r reply || [[ $reply != y && $reply != Y ]]; then
        echo '已取消。'
        return 1
    fi
}

# recover_admin 只通过一次性管理容器恢复管理员，口令不进入参数、环境或文件。
recover_admin() (
    set +x
    set +a
    local current_email new_email replacement repeat
    export -n current_email new_email replacement repeat
    echo '修改 PI-LAS 管理员登录邮箱和密码，无需旧密码。输入密码时不回显。'
    printf '原管理员邮箱（仅一位启用管理员时可直接回车）：'
    IFS= read -r current_email
    printf '新登录邮箱（回车保留原邮箱）：'
    IFS= read -r new_email
    printf '新密码（输入时不显示）：'
    IFS= read -rs replacement
    printf '\n重复新密码：'
    IFS= read -rs repeat
    printf '\n'
    if [[ ! $replacement =~ [^[:space:]] ]]; then
        echo '新密码不能为空或全为空白字符，未修改登录信息。' >&2
        return 1
    fi
    if [[ $replacement != "$repeat" ]]; then
        echo '两次输入的新密码不一致，未修改登录信息。' >&2
        return 1
    fi
    confirm_action '确认修改该管理员的登录信息并撤销原会话。'
    if ! builtin printf '%s\n' "$current_email" "$new_email" "$replacement" |
        docker compose run --rm --no-deps -T admin recover-admin; then
        echo '未确认修改成功。请根据上方错误提示修正后重新执行 pi-las admin。' >&2
        return 1
    fi
    echo '管理员登录信息已更新，请使用新密码重新登录。'
)

# download_test_data 在宿主机获取固定版本的公开样例，不访问工作台或存储凭证。
download_test_data() {
    if ! command -v python3 >/dev/null; then
        echo '下载测试数据需要 Python 3，也可从 GitHub Releases 手动下载 ZIP。' >&2
        return 1
    fi
    # 公开样例必须能被容器内的非特权用户读取，实例外层目录仍为私有。
    (umask 022 && python3 -I - "https://github.com/sunqirui1987/pi-las/releases/download/test-data-v1/pi-las-test-data-v1.zip" <<'PILAS_DATA'
"""仅在完整包通过发布摘要校验后解压，失败时清理本次临时文件。"""
import hashlib
import http.client
import sys
import tempfile
import urllib.error
import urllib.request
import zipfile
from pathlib import Path

ARCHIVE_BYTES = 255346009
ARCHIVE_SHA256 = "7c224e3bcf5d35651f0147159281c779b0dd86b9aca084563f4f5b6ad683b91f"
TARGET = Path.cwd() / "test_data"


def download(url, archive):
    """分块读取公开附件，拒绝超长、截断或与固定版本不符的响应。"""
    print("正在从 GitHub 下载 SO-101 测试数据（约 244 MiB）…", flush=True)
    digest = hashlib.sha256()
    with urllib.request.urlopen(url, timeout=60) as response, archive.open("xb") as output:
        while True:
            block = response.read(1024 * 1024)
            if not block:
                break
            if output.tell() + len(block) > ARCHIVE_BYTES:
                raise SystemExit("测试数据包超过预期大小，已停止下载。")
            digest.update(block)
            output.write(block)
    if archive.stat().st_size != ARCHIVE_BYTES or digest.hexdigest() != ARCHIVE_SHA256:
        raise SystemExit("测试数据包不完整或 SHA-256 不符，未解压，请重试。")


def install():
    """在同一文件系统暂存，下载期间新建的目标也不得覆盖。"""
    if TARGET.is_symlink() or (TARGET.exists() and not TARGET.is_dir()):
        raise SystemExit("test_data 已存在且不是普通目录，请移走该路径后重试。")
    if TARGET.is_dir():
        print(f"保留已有目录 {TARGET}，跳过下载。")
        return
    with tempfile.TemporaryDirectory(prefix=".pi-las-data-", dir=TARGET.parent) as staging:
        archive = Path(staging) / "data.zip"
        download(sys.argv[1], archive)
        with zipfile.ZipFile(archive) as package:
            package.extractall(staging)
        if TARGET.is_symlink() or TARGET.exists():
            raise SystemExit("下载期间目标路径已出现，保留原文件。")
        (Path(staging) / "test_data").rename(TARGET)
    print(f"已校验并解压到 {TARGET}。可查看 preview.jpg 预览录制。工作流随导入命令安装。")


try:
    install()
except urllib.error.HTTPError as error:
    raise SystemExit(f"测试数据下载失败，HTTP {error.code}，请稍后重试。")
except (urllib.error.URLError, http.client.HTTPException, TimeoutError):
    raise SystemExit("下载中断，请检查网络和 GitHub 访问后重试。")
except (OSError, zipfile.BadZipFile) as error:
    raise SystemExit(f"测试数据写入或解压失败，请检查磁盘空间和目录权限（{type(error).__name__}）。")
except KeyboardInterrupt:
    raise SystemExit("测试数据下载已取消。")
PILAS_DATA
    )
}

# show_config 只在运行中的 API 容器内读取配置，宿主终端仅接收允许展示的字段。
show_config() {
    docker compose exec -T api python3 - <<'PILAS_CONFIG'
"""按固定字段展示配置，解析异常不得带出原始 YAML 片段。"""
import re
import sys
from pathlib import Path

import yaml


def display_config():
    """仅投影容器运行设置，不展开凭证、未知字段或嵌套对象。"""
    path = Path("/config/config.yaml")
    if not path.is_file() or path.stat().st_size > 1 << 20:
        raise ValueError
    settings = yaml.safe_load(path.read_bytes())
    queue = settings.get("task_queue", {})
    ros = settings.get("ros2", {})
    address = settings["listen_address"]
    origin = settings["console_origin"]
    if not re.fullmatch(r"[a-zA-Z0-9.:-]+", address):
        raise ValueError
    if not re.fullmatch(r"same-origin|https?://[a-zA-Z0-9.:-]+", origin):
        raise ValueError
    view = {
        "listen_address": address,
        "console_origin": origin,
        "database_url": "[已隐藏]",
    }
    if "concurrency" in queue:
        if type(queue["concurrency"]) is not int:
            raise ValueError
        view["task_queue"] = {"concurrency": queue["concurrency"]}
    if ros:
        if ros.get("runtime", "native") not in ("native", "docker"):
            raise ValueError
        if type(ros.get("domain_id", 0)) is not int:
            raise ValueError
        view["ros2"] = {key: ros[key] for key in ("runtime", "domain_id") if key in ros}
    if "admin" in settings:
        view["admin"] = "[已隐藏]"
    print("# /config/config.yaml（只读）")
    print(yaml.safe_dump(view, allow_unicode=True, sort_keys=False), end="")


try:
    display_config()
except (OSError, ValueError, TypeError, KeyError, AttributeError, RecursionError, yaml.YAMLError):
    sys.exit("无法安全读取 config.yaml，请检查文件和字段格式。")
PILAS_CONFIG
}

# diagnose_instance 分别检查配置、数据库和经 Web 转发的网关，失败不跳过后续探测。
diagnose_instance() {
    local failed=0
    if docker compose config --quiet; then
        echo 'Compose 配置正常。'
    else
        failed=1
    fi
    if ! docker compose exec -T postgres pg_isready -h 127.0.0.1 -U postgres -d pilas; then
        echo '数据库未就绪，请检查 pi-las status。' >&2
        failed=1
    fi
    if docker compose exec -T web node -e '
        try {
            const response = await fetch("http://127.0.0.1:3000/healthz", {
                signal: AbortSignal.timeout(5000),
                redirect: "error",
            })
            if (response.status !== 204) {
                process.exitCode = 1
            }
        } catch {
            process.exitCode = 1
        }' --input-type=module; then
        echo '控制台和网关健康检查通过。'
    else
        echo '控制台或网关异常，请检查 pi-las web-logs 和 pi-las logs。' >&2
        failed=1
    fi
    df -h .
    return "$failed"
}

# list_backups 仅列出安装器私有备份目录，文件存在不代表可恢复。
list_backups() {
    local directory found=0
    for directory in backup.????????; do
        if [[ ! -d $directory || -L $directory ]]; then
            continue
        fi
        found=1
        if [[ ! -s $directory/pilas.dump || ! -s $directory/keys.tar ]]; then
            printf '文件不完整  %s\n' "$directory"
        else
            du -sh "$directory"
        fi
    done
    if [[ $found == 0 ]]; then
        echo '尚无本地备份。可执行 pi-las backup。'
    fi
}

# purge_instance 只删除本项目四个具名卷。先核对所有权，再停应用并验证备份。
purge_instance() {
    local reply name volume owner backup
    local -a volumes=()
    if [[ -e initial/config.yaml || -L initial/config.yaml ]]; then
        echo '请先安全移走 initial/config.yaml，避免下次启动重新创建预配账号。' >&2
        return 1
    fi
    printf '将删除 %s 的数据库、账号、工作流、配置卷和密钥。保留本地备份、部署文件与云端对象。\n' "$project"
    printf '请输入完整项目名确认删除：'
    if ! IFS= read -r reply || [[ $reply != "$project" ]]; then
        echo '项目名不匹配，已取消。' >&2
        return 1
    fi
    for name in postgres-data database-secrets gateway-config gateway-keys; do
        volume="${project}_$name"
        owner=$(docker volume inspect --format '{{index .Labels "com.docker.compose.project"}}/{{index .Labels "com.docker.compose.volume"}}' "$volume")
        if [[ $owner != "$project/$name" ]]; then
            echo '卷归属不符，已中止。' >&2
            return 1
        fi
        volumes+=("$volume")
    done
    confirm_action '将停机备份，通过校验后删除数据卷。请确认在途任务已结束。'
    prepare_backup
    echo '备份或删除中断时，请检查数据卷后用 pi-las start 恢复。'
    docker compose stop web api
    docker compose up -d --no-deps --wait --wait-timeout 120 postgres
    backup_instance "$backup"
    echo '备份通过检查，请保管好备份。'
    docker compose down
    docker volume rm "${volumes[@]}"
    echo '实例数据卷已删除。pi-las start 将启动空工作台，请用 pi-las init-admin 创建首位管理员。'
}

# show_panel 常用操作可按编号或名称执行，非交互终端也能阅读。
show_panel() {
    printf '\n  PI-LAS  工作台管理  ·  %.12s\n' "$current"
    show_access
    cat <<'PILAS_MENU'
  ── 服务与版本 ─────────────────────────────────────────
   1  实例信息     info           5  网关日志     logs
   2  启动服务     start          6  立即备份     backup
   3  停止服务     stop           7  升级版本     upgrade
   4  重启应用     restart        8  修改管理员邮箱和密码  admin
   9  查看配置     config        10  首位管理员   init-admin
  11  导入测试数据 test_data     12  启动日志     startup-logs
  ── 诊断与备份 ─────────────────────────────────────────
  16  本机状态     status        17  服务自检     doctor
  18  控制台日志   web-logs      19  资源占用     stats
  20  本地备份列表 backups
  ── 实例维护（需要确认）────────────────────────────────
  21  同版本重装   reinstall     22  卸载保留数据 uninstall
  23  删除数据卷   purge
   0  退出
PILAS_MENU
}

# panel_loop 每次在独立进程中执行操作，失败返回菜单，不影响子命令的错误退出。
panel_loop() {
    local choice
    while true; do
        check_instance
        show_panel
        printf '请输入编号 [0-12、16-23] 或命令名：'
        if ! IFS= read -r choice; then
            return 0
        fi
        case $choice in
            0|q|exit)
                return 0
                ;;
            3|stop|4|restart|7|upgrade|uprade)
                if ! confirm_action '操作可能中断服务，请确认在途任务已结束。'; then
                    continue
                fi
                ;;
            "")
                continue
                ;;
        esac
        if ! "$script" "$choice"; then
            echo '操作失败，请检查上方提示。' >&2
        fi
    done
}

# manage_instance 从命令文件真实路径定位部署，直接调用和交互菜单共用同一分发。
manage_instance() {
    local script current project backup action
    local -a commands=(
        exit info start stop restart logs backup upgrade admin
        config init-admin test_data startup-logs
        [16]=status doctor web-logs stats backups reinstall uninstall purge
    )
    script=$(realpath "$0")
    cd "$(dirname "$script")/.."
    clean_environment
    if [[ $# -eq 0 ]]; then
        panel_loop
        return
    fi
    if [[ $# -ne 1 ]]; then
        echo '每次只能指定一个操作，请执行 pi-las 查看菜单。' >&2
        return 2
    fi
    action=$1
    if [[ $action =~ ^([1-9]|1[0-2]|1[6-9]|2[0-3])$ ]]; then
        action=${commands[$action]}
    fi
    case "$action" in
        start|stop|restart|backup|upgrade|uprade|init-admin|admin|test_data|reinstall|uninstall|purge|delete)
            lock_instance
            ;;
    esac
    check_instance
    export COMPOSE_FILE=docker-compose.yml
    export COMPOSE_PROJECT_NAME="$project"
    case "$action" in
        info)
            instance_info
            ;;
        start)
            docker compose up -d --wait --wait-timeout 180
            ;;
        stop)
            docker compose stop web api postgres
            ;;
        restart)
            docker compose stop web api
            docker compose up -d --wait --wait-timeout 180
            ;;
        startup-logs)
            docker compose logs --tail=100 prepare postgres migrate api web
            ;;
        logs)
            docker compose logs --tail=50 api
            ;;
        backup)
            prepare_backup
            backup_instance "$backup"
            echo '数据库与密钥已备份，请加密后另存。'
            ;;
        upgrade|uprade)
            upgrade_instance
            ;;
        init-admin)
            # 只在已启动的实例上补建首位管理员，密码由管理容器从终端读取。
            docker compose run --rm --no-deps admin
            ;;
        admin)
            recover_admin
            ;;
        test_data)
            download_test_data
            # 数据只读挂载，API 容器通过终端验证成员并使用本实例的录制授权。
            docker compose run --rm --no-deps --volume "$PWD/test_data:/samples:ro" api load-test-data
            ;;
        status)
            docker compose ps -a --format 'table {{.Service}}\t{{.Status}}\t{{.Ports}}'
            ;;
        doctor)
            diagnose_instance
            ;;
        web-logs)
            docker compose logs --tail=50 web
            ;;
        stats)
            docker compose stats --no-stream
            ;;
        config)
            show_config
            ;;
        backups)
            list_backups
            ;;
        reinstall)
            confirm_action '将按当前版本重建服务，保留配置和数据卷。请确认在途任务已结束。'
            docker compose config --quiet
            docker compose up -d --force-recreate --wait --wait-timeout 180
            echo '同版本重装成功。'
            ;;
        uninstall)
            confirm_action '将移除本实例容器和网络，保留数据卷、部署目录和命令。请确认在途任务已结束。'
            docker compose down
            echo '已卸载服务。可用 pi-las reinstall 恢复。'
            ;;
        purge|delete)
            purge_instance
            ;;
        --help|-h|help)
            show_panel
            ;;
        *)
            echo '无效操作，请执行 pi-las 查看菜单。' >&2
            return 2
            ;;
    esac
}

# write_command 管道安装没有可复制的脚本文件，只输出管理命令需要的函数。
write_command() {
    local file
    if [[ -L bin || -d bin/pi-las ]]; then
        echo '请检查实例 bin 目录和 pi-las 文件类型。' >&2
        return 1
    fi
    mkdir -p bin
    file=$(mktemp bin/.pi-las.XXXXXXXX)
    {
        printf '#!/usr/bin/env bash\n# PI-LAS 实例管理命令，由安装脚本生成。\nset -euo pipefail\n'
        printf 'readonly repository=%q\n' "$repository"
        declare -f check_docker clean_environment latest_release main_revision download_release \
            check_instance instance_info compare_release copy_release verify_gateway_keys backup_instance \
            prepare_backup restore_release switch_release lock_instance upgrade_instance \
            confirm_action recover_admin download_test_data show_config diagnose_instance list_backups purge_instance \
            show_access show_panel panel_loop manage_instance
        printf 'manage_instance "$@"\n'
    } > "$file"
    bash -n "$file"
    chmod 755 "$file"
    mv -f "$file" bin/pi-las
}

# link_command 只链接当前实例生成的命令，不提权或替换已有的同名命令。
link_command() {
    local directory=${PILAS_BIN_DIR:-}
    if [[ -z $directory ]]; then
        if [[ $EUID == 0 ]]; then
            directory=/usr/local/bin
        else
            directory=$HOME/.local/bin
        fi
    fi
    if [[ ! $directory = /* ]]; then
        echo 'PILAS_BIN_DIR 必须是绝对路径。' >&2
        return 1
    fi
    mkdir -p "$directory"
    if [[ ! "$directory/pi-las" -ef "$PWD/bin/pi-las" ]]; then
        if [[ -e "$directory/pi-las" || -L "$directory/pi-las" ]]; then
            printf '已保留原命令，请使用 %s/bin/pi-las 管理本实例。\n' "$PWD" >&2
            return 0
        fi
        ln -s "$PWD/bin/pi-las" "$directory/pi-las"
    fi
    printf '输入 pi-las 打开管理面板。命令路径：%s/pi-las\n' "$directory"
    if [[ :$PATH: != *":$directory:"* ]]; then
        printf '请把 %s 加入 PATH，或直接使用命令的绝对路径。\n' "$directory"
    fi
}

readonly repository=sunqirui1987/pi-las

# write_release_files 仓库入口每次查询最新发布。Release 附件由打包器替换此函数。
write_release_files() {
    local version=${PILAS_VERSION:-} source
    if [[ -z $version ]]; then
        version=$(latest_release)
        if source=$(main_revision) && [[ $source != "$version" ]]; then
            printf 'main 源码为 %s，正在使用最新成功发布的镜像 %s。\n' "$source" "$version"
        fi
    fi
    download_release "$version"
}

# 管道完整接收入口后才允许创建或操作实例。
{
    install_pilas "$@"
}
