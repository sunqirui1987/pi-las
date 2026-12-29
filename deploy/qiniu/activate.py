"""仅在实例所有者的私有终端初始化管理员。没有公开注册接口或预设密码。"""

import fcntl
import getpass
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

STATE = Path.home() / ".pi-las"
ROOT = Path(__file__).resolve().parents[2]
RUNTIME = ROOT / ".pilas/las"


def configuration(origin):
    """网关只读取此配置，PostgreSQL 仅允许私有套接字连接。"""
    return {
        "database_url": f"host={STATE} user=pilas dbname=postgres sslmode=disable",
        "listen_address": "127.0.0.1:8080",
        "console_origin": origin,
        "task_queue": {"concurrency": 2},
    }


def write_config(config):
    """原子替换私有 YAML，禁止公开引导口令驻留在网关配置。"""
    with tempfile.NamedTemporaryFile("w", dir=STATE, delete=False) as target:
        json.dump(config, target)
    os.replace(target.name, STATE / "config.yaml")


def activate(origin, email, password):
    """一次性绑定真实地址，迁移成功后通知监督进程重新加载。"""
    if not re.fullmatch(
        r"https://[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+", origin
    ):
        raise SystemExit("请填写平台提供的完整 HTTPS 原点，不含路径、端口或参数")
    if not email.strip() or len(password) < 12:
        raise SystemExit("请输入邮箱及至少 12 个字符的密码")
    with (STATE / "setup.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if (STATE / "active").exists():
            raise SystemExit("已完成初始化，不能重复设置管理员")
        config = configuration(origin)
        # 临时文件仅当前用户可读，子进程只收到路径。使用已有迁移命令，不直接写业务表。
        with tempfile.NamedTemporaryFile("w", dir=STATE) as temp:
            admin = {"email": email, "name": "Admin", "password": password}
            json.dump({**config, "admin": admin}, temp)
            temp.flush()
            subprocess.run([RUNTIME / "bin/migrate", "-config", temp.name], check=True)
        write_config(config)
        (STATE / "active").touch(mode=0o600)


def main():
    """交互式收集部署原点和首位管理员信息，不在参数或日志中传递密码。"""
    os.umask(0o077)
    if not os.isatty(0):
        raise SystemExit("请使用实例交互终端")
    origin = input("应用 HTTPS 地址：").strip().lower().rstrip("/")
    email = input("管理员邮箱：").strip()
    password = getpass.getpass("初始密码（至少 12 个字符）：")
    if password != getpass.getpass("再次输入："):
        raise SystemExit("两次密码不一致")
    activate(origin, email, password)
    print("初始化成功，等待网关重新就绪后访问 /login。")


if __name__ == "__main__":
    main()
