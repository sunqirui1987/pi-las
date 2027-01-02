"""为源码工作台准备私有 YAML 和本机 PostgreSQL。平台密钥始终留在 .env 和加密仓储中。"""

import os
import re
import socket
import subprocess
import tempfile
from pathlib import Path
from urllib.parse import unquote, urlsplit

import yaml

from gateway import Failure, require


def private_yaml(path, values):
    """保留其他手工配置，同目录原子替换并限制为本人读写。"""
    text = yaml.safe_dump(values, allow_unicode=True, sort_keys=False)
    with tempfile.TemporaryDirectory(dir=path.parent) as staging:
        output = Path(staging) / path.name
        output.touch(mode=0o600)
        output.write_text(text, encoding="utf-8")
        os.replace(output, path)


def read_config(path):
    """优先保留原有配置，缺失时从对应样例开始。拒绝将私有字段写到链接目标。"""
    require(not path.is_symlink(), "配置文件不能是链接")
    source = path if path.exists() else path.with_suffix(".example.yaml")
    data = yaml.safe_load(source.read_bytes())
    require(isinstance(data, dict), "工作台 YAML 格式无效")
    return data


def loopback(address):
    """开发环境的 API 与控制台只使用本机固定端口。"""
    require(
        address.hostname in ("127.0.0.1", "localhost", "::1")
        and address.port
        and not address.username
        and not address.password
        and not address.path
        and not address.query
        and not address.fragment,
        "开发监听地址必须是回环地址和固定端口",
    )
    return address.port


def prepare(values, directory=Path("configs")):
    """解析整套启动字段，校验完成后才写文件。管理员只用于首次建号和本次身份验证。"""
    config_path = directory / "config.yaml"
    postgres_path = directory / "postgres.yaml"
    config = read_config(config_path)
    postgres = read_config(postgres_path)
    for key in ("DATABASE_URL", "LISTEN_ADDRESS", "CONSOLE_ORIGIN"):
        if key in values:
            require(values[key], f"{key} 不能为空")
            config[key.lower()] = values[key]
    if "ADMIN_EMAIL" in values:
        config["admin"] = {
            key: values["ADMIN_" + key.upper()] for key in ("email", "name", "password")
        }
    api = urlsplit("//" + config["listen_address"])
    console = urlsplit(config["console_origin"])
    require(console.scheme == "http", "本地控制台需要 HTTP 回环地址")
    require(loopback(api) != loopback(console), "控制台与网关端口不能相同")
    db = urlsplit(config["database_url"])
    require(
        db.scheme in ("postgres", "postgresql")
        and db.hostname
        and db.username
        and db.password
        and db.path.startswith("/")
        and db.path != "/"
        and not db.fragment,
        "请检查 DATABASE_URL 的协议、账号、密码和数据库名",
    )
    if db.password == "REPLACE_WITH_LOCAL_PASSWORD":
        raise Failure("请按 .env.example 在仓库根 .env 填写本机数据库和管理员配置")
    if db.hostname in ("localhost", "127.0.0.1", "::1"):
        user = unquote(db.username)
        name = unquote(db.path[1:])
        require(
            all(re.fullmatch(r"[A-Za-z_][A-Za-z_0-9-]{0,62}", x) for x in (user, name)),
            "开发库用户名或库名无效",
        )
        service = postgres["services"]["postgres"]
        service["environment"].update(
            POSTGRES_USER=user,
            POSTGRES_DB=name,
            POSTGRES_PASSWORD=unquote(db.password).replace("$", "$$"),
        )
        host = "[::1]" if db.hostname == "::1" else "127.0.0.1"
        service["ports"] = [f"{host}:{db.port or 5432}:5432"]
        private_yaml(postgres_path, postgres)
    private_yaml(config_path, config)
    return db


def initialize(values):
    """优先使用正在运行的数据库。只有回环端口明确拒绝连接才启动开发库。"""
    db = prepare(values)
    print("已核对本机配置，准备数据库。", flush=True)
    if db.hostname in ("localhost", "127.0.0.1", "::1"):
        try:
            with socket.create_connection((db.hostname, db.port or 5432), timeout=3):
                pass
        except ConnectionRefusedError:
            subprocess.run(["make", "pg"], check=True)
    subprocess.run(["make", "migrate"], check=True)
    if not Path("frontend/node_modules/next/dist/bin/next").is_file():
        subprocess.run(["make", "ui-install"], check=True)
