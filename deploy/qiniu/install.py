"""七牛 LAS 非特权安装。固定工具来源、架构与摘要，不需要 Docker 或系统包管理器。"""

import base64
import hashlib
import json
import os
import platform
import shutil
import subprocess
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
RUNTIME = ROOT / ".pilas" / "las"
CACHE = RUNTIME / "cache"
PACKAGES = {
    "amd64": {
        "node": "f625d97cd707df4ff96254916fbc5ff014f09c09effe5a1e0ca8f6d41a8789d4",
        "go": "a21ae5633a269bcd7e90cf767e48225633795e99d831742cbf3397064fee7712",
        "pg": "99xFwRl+/dokUUBDjUC42CKUrWU+o9iJlbk4U7/S0RJ3fN3I2g3Dmcj1SBgKllrgvFXPRboqMB+SsApm6/W9EQ==",
        "ffmpeg": "4749aa8d7c46c0c194373e97d0dba0b8cee66cd1c4fcea84a91ac37d46f79dc1",
        "wheel": "5d/14/3b70aad546d18016d41ab45f41046ea0ab857a9b353fdf12f3f07a7a6f15/imageio_ffmpeg-0.8.2-py3-none-manylinux_2_28_x86_64.whl",
    },
    "arm64": {
        "node": "d28c8a5bf0a808f0ed434a1dce8c54ae98f0371c0bd86ac58abc613f73e6643f",
        "go": "9bf234ea70ffec9347fdf6b22ce4add51717d3386a38a441e8c8743fceb5eaee",
        "pg": "JdqwvzY4BH8upLWA8vWw2dPa0xX0zkwc2nFOYg01Xg2ZpiEF4wYgLbmOvKe0Yxtmb8IAlPtyRIDtND79L7ILDw==",
        "ffmpeg": "adc2265a001ea60b92b11898c01e47a4d1f3ff8443d7d5992c8e907dbfe8da92",
        "wheel": "1f/bb/215ed2738b3bc7ecfd2021d6017fcecfdd596615ff2ee4316e04ddd34868/imageio_ffmpeg-0.8.2-py3-none-manylinux_2_28_aarch64.whl",
    },
}


def fetch(name, url, digest):
    """缓存命中也验证内容。PostgreSQL 使用 npm 的 SHA-512，其余用发布方 SHA-256。"""
    path = CACHE / name
    if not path.is_file():
        temp = path.with_suffix(".partial")
        subprocess.run(
            [
                "curl",
                "-fsSL",
                "--proto",
                "=https",
                "--retry",
                "3",
                "--retry-all-errors",
                "--max-time",
                "300",
                "-o",
                temp,
                url,
            ],
            check=True,
        )
        temp.replace(path)
    checksum = hashlib.sha256() if len(digest) == 64 else hashlib.sha512()
    with path.open("rb") as archive:
        while chunk := archive.read(1024 * 1024):
            checksum.update(chunk)
    if len(digest) == 64:
        actual = checksum.hexdigest()
    else:
        actual = base64.b64encode(checksum.digest()).decode("ascii")
    if actual != digest:
        path.unlink()
        raise SystemExit(f"{name} 完整性校验失败")
    return path


def unpack(name, archive):
    """只解包已验证的固定发行包，不触碰运行数据库。"""
    target = RUNTIME / name
    target.mkdir(exist_ok=True)
    subprocess.run(["tar", "-xzf", archive, "--strip-components=1", "-C", target], check=True)


def tools():
    """为 Linux 两种架构安装用户态构建工具、PostgreSQL 与媒体编码器。"""
    arch = {"x86_64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(platform.machine())
    if platform.system() != "Linux" or not arch or os.geteuid() == 0:
        raise SystemExit("需要非 root 的 Linux x86_64 或 ARM64 模板")
    packages = PACKAGES[arch]
    node_arch = "x64" if arch == "amd64" else "arm64"
    CACHE.mkdir(parents=True, exist_ok=True)
    (RUNTIME / "bin").mkdir(exist_ok=True)
    node = f"https://nodejs.org/dist/v24.19.0/node-v24.19.0-linux-{node_arch}.tar.gz"
    unpack("node", fetch("node.tar.gz", node, packages["node"]))
    if not shutil.which("go") or "go1.25.14 " not in subprocess.check_output(
        ["go", "version"], text=True, env={**os.environ, "GOTOOLCHAIN": "local"}
    ):
        go = f"https://go.dev/dl/go1.25.14.linux-{arch}.tar.gz"
        unpack("go", fetch("go.tar.gz", go, packages["go"]))

    postgres = f"https://registry.npmjs.org/@embedded-postgres/linux-{node_arch}/-/linux-{node_arch}-16.16.0-beta.19.tgz"
    unpack("postgres", fetch("postgres.tgz", postgres, packages["pg"]))
    # npm 发布包把动态库的相对链接列在清单中。
    pg = RUNTIME / "postgres"
    for link in json.loads((pg / "native/pg-symlinks.json").read_text()):
        target = pg / link["target"]
        if not target.is_symlink():
            target.symlink_to(os.path.relpath(pg / link["source"], target.parent))
    wheel = fetch(
        "ffmpeg.whl",
        "https://files.pythonhosted.org/packages/" + packages["wheel"],
        packages["ffmpeg"],
    )
    encoder = RUNTIME / "bin/ffmpeg"
    with zipfile.ZipFile(wheel) as files:
        (binary,) = [n for n in files.namelist() if n.startswith("imageio_ffmpeg/binaries/ffmpeg-")]
        with files.open(binary) as source, encoder.open("wb") as output:
            shutil.copyfileobj(source, output)
    encoder.chmod(0o700)
    subprocess.run(
        [
            encoder,
            "-v",
            "error",
            "-f",
            "lavfi",
            "-i",
            "color=size=32x32",
            "-frames:v",
            "1",
            "-c:v",
            "libx264",
            "-f",
            "null",
            "-",
        ],
        check=True,
    )
    subprocess.run([pg / "native/bin/postgres", "--version"], check=True)


def main():
    """串行构建网关、迁移命令和真实控制台，限制小规格实例的编译并发。"""
    os.umask(0o077)
    tools()
    os.environ["PATH"] = f"{RUNTIME}/node/bin:{RUNTIME}/go/bin:" + os.environ["PATH"]
    os.environ.update(GOMAXPROCS="2", CGO_ENABLED="0", NEXT_TELEMETRY_DISABLED="1")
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
        [
            "npm",
            "ci",
            "--no-audit",
            "--no-fund",
            "--replace-registry-host=always",
            "--registry=https://registry.npmjs.org",
        ],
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
