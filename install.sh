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
    version=${PILAS_VERSION:-sha-2d218074d88fbd327fed6604ec37ac21d31e719e}
    if [[ $version =~ ^sha-[0-9a-f]{40}$ ]]; then
        revision=${version#sha-}
    elif [[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]]; then
        revision=$version
    else
        echo 'PILAS_VERSION 必须是已发布的版本标签或 sha- 加完整提交号。' >&2
        return 1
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
    printf 'PILAS_REGISTRY=ghcr.io/%s\nPILAS_TAG=%s\n' "$repository" "$version" > .env
}

# 完整接收脚本后才进入安装步骤，避免管道中断时执行未完成的命令。
{
    install_pilas "$@"
}
