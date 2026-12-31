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

# install_pilas 默认只创建新实例，已有实例只能显式单独安装管理命令。
install_pilas() (
    if [[ $# -eq 1 && $1 == --install-cli ]]; then
        check_instance
        install_command
        return
    fi
    if [[ $# -gt 1 || ( $# -eq 1 && $1 != --install-only ) ]]; then
        echo '用法：bash install.sh [--install-only | --install-cli]' >&2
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
        write_command
        return 0
    fi

    # 仅使用本次安装的 Compose 文件与版本，避免调用者的同名变量改变目标项目。
    clean_environment
    docker compose pull postgres api web
    docker compose up -d --wait --wait-timeout 180
    install_command
    check_instance
    echo 'PI-LAS 已启动：http://127.0.0.1:13000/login'
    # wget 管道占用标准输入。仅从控制终端交互读取，密码由现有 admin 命令处理。
    if [[ -t 1 ]] && ( : </dev/tty ) 2>/dev/null; then
        docker compose run --rm admin </dev/tty
    else
        echo '未连接交互终端，请在部署目录执行 docker compose run --rm admin。'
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

# backup_instance 使用 PostgreSQL 一致性快照和只读密钥归档，不导出七牛对象。
backup_instance() {
    local backup=$1
    docker compose exec -T postgres pg_dump -U postgres -Fc pilas > "$backup/pilas.dump"
    docker compose exec -T postgres pg_restore --list < "$backup/pilas.dump" >/dev/null
    docker compose run --rm --no-deps -T --entrypoint tar prepare -C /keys -cf - . > "$backup/keys.tar"
    if [[ $(tar -tf "$backup/keys.tar" | grep -c '\.key$') -ne 3 ]]; then
        echo '网关密钥备份不完整，操作中止。' >&2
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
        echo '迁移已成功，保留新版。请检查日志后在实例目录执行 docker compose up -d --wait 重试。' >&2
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

# show_panel 常用操作可按编号或名称执行，非交互终端也能阅读。
show_panel() {
    printf '\n  PI-LAS  工作台管理  ·  %.12s\n' "$current"
    echo '  ────────────────────────────────────────────'
    show_access
    echo '  ────────────────────────────────────────────'
    echo '  1  实例信息  info        5  网关日志  logs'
    echo '  2  启动服务  start       6  备份数据  backup'
    echo '  3  停止服务  stop        7  升级版本  upgrade'
    echo '  4  重启应用  restart     8  首位管理员 admin'
    echo '  0  退出'
    echo '  ────────────────────────────────────────────'
}

# panel_loop 每次在独立进程中执行操作，失败返回菜单，不影响子命令的错误退出。
panel_loop() {
    local choice answer
    while true; do
        check_instance
        show_panel
        printf '请选择 [0-8]：'
        if ! IFS= read -r choice; then
            return 0
        fi
        case $choice in
            0|q|exit)
                return 0
                ;;
            3|stop|4|restart|7|upgrade|uprade)
                printf '操作可能中断服务，请确认在途任务已结束。继续？[y/N] '
                if ! IFS= read -r answer || [[ $answer != y && $answer != Y ]]; then
                    echo '已取消。'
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
    local script current project backup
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
    case "$1" in
        2|start|3|stop|4|restart|6|backup|7|upgrade|uprade|8|admin)
            lock_instance
            ;;
    esac
    check_instance
    case "$1" in
        1|info)
            instance_info
            ;;
        2|start)
            docker compose up -d --wait --wait-timeout 180
            ;;
        3|stop)
            docker compose stop web api postgres
            ;;
        4|restart)
            docker compose stop web api
            docker compose up -d --wait --wait-timeout 180
            ;;
        5|logs)
            docker compose logs --tail=50 api
            ;;
        6|backup)
            prepare_backup
            backup_instance "$backup"
            echo '数据库与密钥已备份，请加密后另存。'
            ;;
        7|upgrade|uprade)
            upgrade_instance
            ;;
        8|admin)
            docker compose run --rm admin
            ;;
        --help|-h)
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
            check_instance instance_info compare_release copy_release backup_instance \
            prepare_backup restore_release switch_release lock_instance upgrade_instance \
            show_access show_panel panel_loop manage_instance
        printf 'manage_instance "$@"\n'
    } > "$file"
    bash -n "$file"
    chmod 755 "$file"
    mv -f "$file" bin/pi-las
}

# install_command 不提权、不替换其他实例或已有的同名命令。
install_command() {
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
    write_command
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
