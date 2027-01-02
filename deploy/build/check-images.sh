#!/usr/bin/env bash
# GitHub 托管运行器直接访问 Docker Hub，沿用部署版的镜像摘要。
set -euo pipefail
export COMPOSE_PROJECT_NAME="pilas-ci-${GITHUB_RUN_ID:?}-${GITHUB_RUN_ATTEMPT:?}"
export PILAS_BASE_REGISTRY=docker.io

# prepare 与 postgres 共用同一镜像，拉取失败时只重试下载。
for attempt in 1 2 3; do
    if docker compose pull postgres; then
        break
    fi
    if (( attempt == 3 )); then
        exit 1
    fi
    sleep "$((attempt * 5))"
done

docker compose build --pull --build-arg PILAS_BASE_REGISTRY="$PILAS_BASE_REGISTRY" api web
trap 'docker compose down --volumes' EXIT
docker compose up -d --pull never --no-build --wait --wait-timeout 180 web
