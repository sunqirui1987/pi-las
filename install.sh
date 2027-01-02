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

# install_pilas 区分部署维护、刷新管理命令和新建实例，已有实例不重复安装。
install_pilas() (
    # 保留旧实例的维护入口，升级流程与 pi-las upgrade 共用。
    if [[ $# -eq 1 && ( $1 == --backup || $1 == --upgrade ) ]]; then
        local current project backup
        clean_environment
        lock_instance
        check_instance
        export COMPOSE_FILE=docker-compose.yml
        export COMPOSE_PROJECT_NAME="$project"
        if [[ $1 == --backup ]]; then
            prepare_backup
            backup_instance "$backup"
            echo '备份已校验，请加密后另存。'
        else
            upgrade_instance
            write_command
        fi
        return
    fi
    if [[ $# -eq 1 && $1 == --install-cli ]]; then
        check_instance
        write_command
        link_command
        return
    fi
    if [[ $# -gt 1 || ( $# -eq 1 && $1 != --install-only ) ]]; then
        echo '用法：bash install.sh [--install-only | --install-cli | --backup | --upgrade]' >&2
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
    echo '在实例目录用 ./bin/pi-las start 启动或重试，失败时查看 docker compose logs。'
    if [[ $# -eq 1 ]]; then
        echo '首次启动后可用 ./bin/pi-las passwd 创建首位管理员。'
        return 0
    fi

    # 仅使用本次安装的 Compose 文件与版本，避免调用者的同名变量改变目标项目。
    clean_environment
    docker compose pull postgres api web
    ./bin/pi-las start
    link_command
    check_instance
    echo 'PI-LAS 已启动：http://127.0.0.1:13000/login'
    # wget 管道占用标准输入。仅从控制终端交互读取，密码由一次性管理容器处理。
    if [[ -t 1 ]] && ( : </dev/tty ) 2>/dev/null; then
        docker compose run --rm --no-deps admin </dev/tty
    else
        echo '未连接交互终端，请在实例目录执行 ./bin/pi-las passwd 创建首位管理员。'
    fi
    show_panel
)

# clean_environment 保证命令只操作当前实例的项目和端口。
clean_environment() {
    unset COMPOSE_FILE COMPOSE_PROJECT_NAME COMPOSE_ENV_FILES COMPOSE_DISABLE_ENV_FILE COMPOSE_PROFILES
    unset PILAS_BASE_REGISTRY PILAS_REGISTRY PILAS_TAG PILAS_PORT PILAS_ORIGIN PILAS_VERSION
}

# github_json 只提取配额耗尽时的恢复时间，不打印响应头或正文。
github_json() {
    local response reset when
    if response=$(wget -q -S -T 20 -t 3 -O- "$1" 2>&1); then
        printf '%s\n' "$response"
        return
    fi
    reset=$(awk '
        tolower($1) == "x-ratelimit-remaining:" { remaining = $2 }
        tolower($1) == "x-ratelimit-reset:" { reset = $2 }
        END { if (remaining == "0" && reset ~ /^[0-9]+$/) print reset }
    ' <<< "$response")
    if [[ -n $reset ]]; then
        when=$(date -d "@$reset" '+%Y-%m-%d %H:%M:%S %Z' 2>/dev/null || date -r "$reset" '+%Y-%m-%d %H:%M:%S %Z' 2>/dev/null || echo "$reset")
        printf 'GitHub API 请求额度已用完，请在服务器时间 %s 后重试。\n' "$when" >&2
    else
        echo '无法访问 GitHub API，请检查网络连接和服务状态。' >&2
    fi
    return 1
}

# latest_release 只接受主分支推送触发且完整成功的 Docker 发布记录。
latest_release() {
    local response url pattern
    url="https://api.github.com/repos/$repository/actions/workflows/docker.yml/runs?branch=main&event=push&status=success&per_page=1"
    pattern='"head_sha"[[:space:]]*:[[:space:]]*"([0-9a-f]{40})"'
    response=$(github_json "$url") || return 1
    if [[ ! $response =~ $pattern ]]; then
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
    response=$(github_json "$url") || return 1
    if [[ ! $response =~ $pattern ]]; then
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
        echo '迁移已成功，保留新版。请用 docker compose logs 排查，再执行 pi-las start 重试。' >&2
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
        chmod 600 .env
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
        echo '未确认修改成功。请根据上方错误提示修正后重新执行 pi-las passwd。' >&2
        return 1
    fi
    echo '管理员登录信息已更新，请使用新密码重新登录。'
)

# platform_command 通过只读 API 镜像获取本版工具。数据、凭证和报告都留在实例端。
platform_command() (
    local action=$1 stage
    if ! command -v uv >/dev/null; then
        echo '请先安装 uv，用于运行 Python 3.12 平台工具。' >&2
        return 1
    fi
    stage=$(mktemp -d)
    trap 'rm -rf -- "$stage"' EXIT
    if ! docker compose cp api:/opt/pi-las-demo/. "$stage/"; then
        echo '请检查本版 API 容器是否已启动，旧镜像需要先升级。' >&2
        return 1
    fi
    if [[ $action == env ]]; then
        uv run --no-project --python 3.12 --with requests "$stage/scripts/e2e/settings.py" --installed
        return
    fi
    export PYTHONPATH="$stage/sdk/python/src"
    export HF_HUB_OFFLINE=1
    local -a python=(uv run --no-project --python 3.12 --with-requirements "$stage/scripts/e2e/requirements.txt")
    if [[ $action == testdata ]]; then
        "${python[@]}" "$stage/scripts/e2e/verify.py" --installed --testdata
    else
        "${python[@]}" "$stage/scripts/e2e/verify.py" --installed
    fi
)

# administrator_password 由操作者选择首次创建或重设，重设失败不会改走创建路径。
administrator_password() {
    local choice
    if [[ ! -t 0 ]]; then
        echo '请在交互终端执行 pi-las passwd。' >&2
        return 1
    fi
    printf '1 创建首位管理员，2 重设已有管理员登录信息，其他输入取消。请选择：'
    IFS= read -r choice
    case $choice in
        1)
            docker compose run --rm --no-deps admin
            ;;
        2)
            recover_admin
            ;;
        *)
            echo '已取消。'
            return 1
            ;;
    esac
}

# clear_instance 在只读挂载配置的管理容器内交互确认，网关和存储卷保持原状。
clear_instance() {
    if [[ ! -t 0 ]]; then
        echo '请在交互终端执行 pi-las cleandata。' >&2
        return 1
    fi
    printf '实例目录：%s\n项目名：%s\n' "$PWD" "$project"
    docker compose run --rm --no-deps admin cleandata --installed
}

# show_panel 无参数时不启动服务或修改设置。
show_panel() {
    cat <<'PILAS_MENU'
  PI-LAS 工作台
  pi-las info       查看实例、版本和服务状态
  pi-las start      启动服务
  pi-las restart    重启应用
  pi-las stop       停止服务
  pi-las upgrade    备份并升级到最新发布版本
  pi-las passwd     创建首位管理员或重设管理员密码
  pi-las env        同步 .env 到平台管理
  pi-las testdata   上传七牛实录并登记设备与 ROS 2 合并数据集
  pi-las demo       运行全部工作流并验证训练发布和导出
  pi-las cleandata  清空数据集、工作流、算子任务和训练记录
PILAS_MENU
}

# manage_instance 只接受具名命令，所有写操作按实例串行执行。
manage_instance() {
    local script current project action
    script=$(realpath "$0")
    cd "$(dirname "$script")/.."
    clean_environment
    if [[ $# -eq 0 ]]; then
        show_panel
        return
    fi
    if [[ $# -ne 1 ]]; then
        show_panel >&2
        return 2
    fi
    action=$1
    case "$action" in
        info)
            ;;
        start|stop|restart|upgrade|passwd|env|testdata|demo|cleandata)
            lock_instance
            ;;
        *)
            show_panel >&2
            return 2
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
        upgrade)
            upgrade_instance
            ;;
        passwd)
            administrator_password
            ;;
        cleandata)
            clear_instance
            ;;
        env|testdata|demo)
            platform_command "$action"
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
        declare -f clean_environment github_json latest_release main_revision check_instance instance_info \
            check_docker compare_release download_release copy_release prepare_backup \
            verify_gateway_keys backup_instance restore_release switch_release upgrade_instance \
            lock_instance confirm_action recover_admin platform_command \
            administrator_password clear_instance show_access show_panel manage_instance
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
    printf '输入 pi-las 查看命令。命令路径：%s/pi-las\n' "$directory"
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
