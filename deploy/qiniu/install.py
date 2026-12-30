"""七牛 LAS 安装真实运行依赖，构建网关、迁移命令和生产控制台。"""

import json
import os
import shutil
import subprocess

from deploy.build import ffmpeg, toolchains

ROOT = toolchains.ROOT
RUNTIME = ROOT / ".pilas" / "las"
PG_DIGESTS = {
    "amd64": "99xFwRl+/dokUUBDjUC42CKUrWU+o9iJlbk4U7/S0RJ3fN3I2g3Dmcj1SBgKllrgvFXPRboqMB+SsApm6/W9EQ==",
    "arm64": "JdqwvzY4BH8upLWA8vWw2dPa0xX0zkwc2nFOYg01Xg2ZpiEF4wYgLbmOvKe0Yxtmb8IAlPtyRIDtND79L7ILDw==",
}


def install_postgres(node_arch, digest):
    """安装七牛实例使用的 PostgreSQL 并验证可执行文件。"""
    postgres = toolchains.fetch(
        "postgres.tgz",
        ("https://registry.npmmirror.com", "https://mirrors.cloud.tencent.com/npm"),
        f"@embedded-postgres/linux-{node_arch}/-/linux-{node_arch}-16.16.0-beta.19.tgz",
        digest,
    )
    toolchains.unpack(RUNTIME / "postgres", postgres)
    # npm 发布包把动态库的相对链接列在清单中。
    pg = RUNTIME / "postgres"
    for link in json.loads((pg / "native/pg-symlinks.json").read_text()):
        target = pg / link["target"]
        if not target.is_symlink():
            target.symlink_to(os.path.relpath(pg / link["source"], target.parent))
    subprocess.run([pg / "native/bin/postgres", "--version"], check=True)


def main():
    """串行构建网关、迁移命令和真实控制台，限制小规格实例的编译并发。"""
    os.umask(0o077)
    arch, node_arch = toolchains.install()
    (RUNTIME / "bin").mkdir(parents=True, exist_ok=True)
    install_postgres(node_arch, PG_DIGESTS[arch])
    ffmpeg.install(arch)
    tools = toolchains.TOOLS
    os.environ["PATH"] = f"{tools}/node/bin:{tools}/go/bin:" + os.environ["PATH"]
    os.environ.update(
        GOPROXY="https://goproxy.cn|https://mirrors.aliyun.com/goproxy",
        GOSUMDB="sum.golang.org https://goproxy.cn/sumdb/sum.golang.org",
        GOTOOLCHAIN="local",
        GOMAXPROCS="2",
        CGO_ENABLED="0",
        NEXT_TELEMETRY_DISABLED="1",
    )
    subprocess.run(
        [
            "go",
            "build",
            "-mod=readonly",
            "-trimpath",
            "-ldflags=-s -w",
            "-o",
            str(RUNTIME / "bin") + "/",
            "./api/cmd/server",
            "./api/cmd/migrate",
        ],
        cwd=ROOT,
        check=True,
    )
    app = ROOT / "frontend"
    subprocess.run(
        ["npm", "ci", "--no-audit", "--no-fund"],
        cwd=app,
        check=True,
    )
    subprocess.run(
        ["npm", "run", "build"],
        cwd=app,
        check=True,
        env={**os.environ, "PILAS_GATEWAY_URL": "http://127.0.0.1:8080"},
    )
    output = app / ".next/standalone"
    shutil.copytree(app / "public", output / "public", dirs_exist_ok=True)
    shutil.copytree(app / ".next/static", output / ".next/static", dirs_exist_ok=True)


if __name__ == "__main__":
    main()
