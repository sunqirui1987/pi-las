"""Linux 构建工具与国内镜像下载。只安装固定摘要的发行包，不启动应用。"""

import base64
import hashlib
import os
import platform
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
TOOLS = ROOT / ".pilas" / "tools"
CACHE = TOOLS / "cache"
PACKAGES = {
    "amd64": {
        "node": "f625d97cd707df4ff96254916fbc5ff014f09c09effe5a1e0ca8f6d41a8789d4",
        "go": "a21ae5633a269bcd7e90cf767e48225633795e99d831742cbf3397064fee7712",
    },
    "arm64": {
        "node": "d28c8a5bf0a808f0ed434a1dce8c54ae98f0371c0bd86ac58abc613f73e6643f",
        "go": "9bf234ea70ffec9347fdf6b22ce4add51717d3386a38a441e8c8743fceb5eaee",
    },
}


def download(path, mirrors, filename):
    """网络失败时切换国内镜像，完整性错误交由调用方终止安装。"""
    for mirror in mirrors:
        print(f"下载 {filename}，来源 {mirror}", file=sys.stderr, flush=True)
        result = subprocess.run(
            [
                "curl",
                "-fsSL",
                "--proto",
                "=https",
                "--retry",
                "1",
                "--retry-all-errors",
                "--connect-timeout",
                "10",
                # 长连接断流时及时重试，不占满单次下载的五分钟上限。
                "--speed-limit",
                "1024",
                "--speed-time",
                "30",
                "--max-time",
                "300",
                "-o",
                path,
                f"{mirror}/{filename}",
            ],
            check=False,
        )
        if result.returncode == 0:
            return
        path.unlink(missing_ok=True)
        print(f"{mirror} 下载失败，curl 错误码 {result.returncode}", file=sys.stderr)
    raise SystemExit(f"{filename} 的国内镜像均不可用")


def fetch(name, mirrors, filename, digest):
    """缓存命中也验证内容。PostgreSQL 使用 npm 的 SHA-512，其余用发布方 SHA-256。"""
    CACHE.mkdir(parents=True, exist_ok=True)
    path = CACHE / name
    archive_path = path
    if not path.is_file():
        archive_path = path.with_suffix(".partial")
        download(archive_path, mirrors, filename)
    checksum = hashlib.sha256() if len(digest) == 64 else hashlib.sha512()
    with archive_path.open("rb") as archive:
        while chunk := archive.read(1024 * 1024):
            checksum.update(chunk)
    if len(digest) == 64:
        actual = checksum.hexdigest()
    else:
        actual = base64.b64encode(checksum.digest()).decode("ascii")
    if actual != digest:
        archive_path.unlink()
        raise SystemExit(f"{name} 完整性校验失败")
    if archive_path != path:
        archive_path.replace(path)
    return path


def unpack(target, archive):
    """只解包已验证的固定发行包，不触碰运行数据库。"""
    target.mkdir(parents=True, exist_ok=True)
    subprocess.run(["tar", "-xzf", archive, "--strip-components=1", "-C", target], check=True)


def linux_arch():
    """将当前平台映射到有固定摘要的 Linux 发行架构。"""
    arch = {"x86_64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(platform.machine())
    if platform.system() != "Linux" or not arch:
        raise SystemExit("需要 Linux x86_64 或 ARM64 环境")
    return arch


def install():
    """安装 Linux 构建工具，返回 Go 与 Node.js 使用的架构名。"""
    arch = linux_arch()
    if os.geteuid() == 0:
        raise SystemExit("请使用非 root 账号安装工具链")
    packages = PACKAGES[arch]
    node_arch = "x64" if arch == "amd64" else "arm64"
    node = fetch(
        "node.tar.gz",
        (
            "https://mirrors.aliyun.com/nodejs-release",
            "https://mirrors.tuna.tsinghua.edu.cn/nodejs-release",
        ),
        f"v24.19.0/node-v24.19.0-linux-{node_arch}.tar.gz",
        packages["node"],
    )
    unpack(TOOLS / "node", node)
    if not shutil.which("go") or "go1.25.14 " not in subprocess.check_output(
        ["go", "version"], text=True, env={**os.environ, "GOTOOLCHAIN": "local"}
    ):
        go = fetch(
            "go.tar.gz",
            ("https://mirrors.aliyun.com/golang", "https://mirrors.nju.edu.cn/golang"),
            f"go1.25.14.linux-{arch}.tar.gz",
            packages["go"],
        )
        unpack(TOOLS / "go", go)
    return arch, node_arch


if __name__ == "__main__":
    os.umask(0o077)
    install()
