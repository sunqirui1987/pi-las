"""生成单机部署的私有配置。拒绝覆盖已有密钥目录，密码不经参数、环境或标准输出传递。"""

import argparse
import json
import os
from pathlib import Path
import re
import secrets


def valid_host(host: str) -> bool:
    """检查域名的长度和分段，空标签或边界连字符会导致原点无法匹配。"""
    label = r"[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?"
    return len(host) <= 253 and all(re.fullmatch(label, part) for part in host.split("."))


def initialize(directory: Path, port: int, email: str, origin: str) -> None:
    """生成首次启动文件。使用宿主账号访问私有挂载，root 部署时容器仍以普通账号运行。"""
    if not 1 <= port <= 65535:
        raise SystemExit("端口必须为 1 至 65535")
    user, _, host = email.partition("@")
    if len(email) > 254 or not re.fullmatch(r"[a-zA-Z0-9_+-]+(?:\.[a-zA-Z0-9_+-]+)*", user) or not valid_host(host):
        raise SystemExit("请填写有效的管理员邮箱")
    if origin:
        match = re.fullmatch(r"https://([a-zA-Z0-9.-]+)(?::([1-9][0-9]{0,4}))?", origin)
        if not match or not valid_host(match[1]) or int(match[2] or 443) > 65535:
            raise SystemExit("外部原点应为 HTTPS 域名，可含端口，无尾斜线")
        # 浏览器的 Origin 省略默认端口并将域名转换为小写。
        origin = origin.lower().removesuffix(":443")
    if (directory / ".env").exists():
        raise SystemExit("目录包含 .env，已停止初始化")
    private = directory / "private"
    try:
        private.mkdir(mode=0o700)
    except FileExistsError:
        raise SystemExit("private 已存在，请使用已有配置或先核实备份") from None
    state = private / "config.yaml.state"
    state.mkdir(mode=0o700)
    uid = os.getuid() or 10001
    gid = os.getgid() or 10001
    password = secrets.token_hex(24)
    # PostgreSQL 在容器内降权后读取单文件挂载。宿主目录仅对部署者开放。
    for name, value in [("postgres_password", secrets.token_hex(24)), ("app_password", password)]:
        path = private / name
        path.write_text(value + "\n", encoding="ascii")
        path.chmod(0o444)
    config = private / "config.yaml"
    address = origin or f"http://127.0.0.1:{port}"
    config.write_text(
        f'database_url: "postgres://pilas:{password}@postgres:5432/pilas?sslmode=disable"\n'
        'listen_address: "0.0.0.0:8080"\n'
        f'console_origin: "{address}"\n'
        "task_queue:\n  concurrency: 4\n"
        "# 迁移成功并安全保存登录信息后，删除下面整个 admin 段。\n"
        "admin:\n"
        f"  email: {json.dumps(email)}\n"
        '  name: "Admin"\n'
        f'  password: "{secrets.token_hex(18)}"\n',
        encoding="utf-8",
    )
    if os.getuid() == 0:
        os.chown(config, uid, gid)
        os.chown(state, uid, gid)
    with (directory / ".env").open("x", encoding="utf-8") as settings:
        settings.write(f"PILAS_UID={uid}\nPILAS_GID={gid}\nPILAS_PORT={port}\n")
    print("已生成 private/config.yaml 和 .env。请妥善保存初始口令和密钥目录。")


def main() -> None:
    """只初始化部署目录，不连接数据库、不启动容器。"""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--email", required=True)
    parser.add_argument("--port", type=int, default=3000)
    parser.add_argument("--origin", default="")
    args = parser.parse_args()
    os.umask(0o077)
    initialize(Path(__file__).resolve().parent, args.port, args.email, args.origin)


if __name__ == "__main__":
    main()
