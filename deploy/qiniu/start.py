"""在同一个 Linux 实例内管理 PostgreSQL、网关和 Next.js，任一进程退出即收束其余服务。"""

import fcntl
import hashlib
import json
import os
import secrets
import signal
import subprocess
import tempfile
import time
from pathlib import Path

STATE = Path.home() / ".pi-las"
ROOT = Path(__file__).resolve().parents[2]
RUNTIME = ROOT / ".pilas/las"
SETUP_FILE = Path.home() / "PI-LAS-setup.txt"
TOOLS = ROOT / ".pilas/tools"
PG = RUNTIME / "postgres/native/bin"
DATA = STATE / "data"
CONFIG = STATE / "config.yaml"
TEMPLATE = Path(__file__).with_name("config.example.yaml")
ADMIN_CONFIG = Path.home() / "PI-LAS-config.yaml"
KEYS = STATE / "config.yaml.state"
PENDING = STATE / "initializing"
INITIALIZED = STATE / "initialized"
stopping = False


def request_stop(signum, frame):
    """只标记停机，避免信号处理打断子进程回收。"""
    global stopping
    stopping = True


def stop(process):
    """先请求优雅退出。只处理当前监督进程启动的子进程。"""
    if process is None or process.poll() is not None:
        return
    process.terminate()
    try:
        process.wait(timeout=25)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()
        print("子进程未在期限内退出，已回收", flush=True)


def private_file(path):
    """只接受运行用户拥有的私有文件，拒绝符号链接。"""
    return (
        not path.is_symlink()
        and path.is_file()
        and path.stat().st_uid == os.getuid()
        and not path.stat().st_mode & 0o077
    )


def prepare_config(web_setup):
    """仅首次复制模板。中断后复用已发布的设置码，不把管理员密码写入网关配置。"""
    if CONFIG.exists():
        if not private_file(CONFIG) or (web_setup and not private_file(SETUP_FILE)):
            raise SystemExit("首次部署配置或设置码不完整，请检查文件和权限")
        return
    dsn = f"host={STATE} user=pilas dbname=postgres sslmode=disable"
    content = TEMPLATE.read_text() + f"database_url: {json.dumps(dsn)}\n"
    if web_setup:
        if not SETUP_FILE.exists():
            with tempfile.NamedTemporaryFile("w", dir=STATE) as secret:
                secret.write(secrets.token_hex(16) + "\n")
                secret.flush()
                os.link(secret.name, SETUP_FILE)
        if not private_file(SETUP_FILE):
            raise SystemExit("请检查设置码文件权限")
        code = SETUP_FILE.read_text().strip()
        if len(code) != 32 or any(c not in "0123456789abcdef" for c in code):
            raise SystemExit("设置码不完整，请检查备份")
        digest = hashlib.sha256(code.encode()).hexdigest()
        content += f'admin_setup_digest: "{digest}"\n'
    with tempfile.NamedTemporaryFile("w", dir=STATE, delete=False) as target:
        target.write(content)
    os.replace(target.name, CONFIG)


def initialize_database():
    """在临时目录完成建库和角色授权，失败不暴露半成品。"""
    with tempfile.TemporaryDirectory(dir=STATE) as staging:
        cluster = Path(staging) / "data"
        subprocess.run(
            [
                PG / "initdb",
                "-D",
                cluster,
                "-U",
                "postgres",
                "--locale=C",
                "-E",
                "UTF8",
                "--auth-local=trust",
                "--auth-host=reject",
            ],
            check=True,
        )
        subprocess.run(
            [PG / "postgres", "--single", "-D", cluster, "postgres"],
            check=True,
            input=b"CREATE ROLE pilas LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;\n"
            b"GRANT CREATE ON SCHEMA public TO pilas;\n",
        )
        cluster.rename(DATA)


def initialize():
    """仅空目录进入首次部署。明确中断的初始化可续跑，已有工作台只核对持久化资料。"""
    if INITIALIZED.is_file():
        if (
            PENDING.exists()
            or not (DATA / "PG_VERSION").is_file()
            or not private_file(CONFIG)
            or not KEYS.is_dir()
        ):
            raise SystemExit("已有工作台的数据库、配置或密钥不完整，请先恢复备份")
        return
    if not PENDING.is_file():
        files = (DATA, CONFIG, KEYS, SETUP_FILE, INITIALIZED)
        if any(path.exists() or path.is_symlink() for path in files):
            raise SystemExit("已有持久化数据缺少初始化标记，请先检查备份")
        mode = "admin" if ADMIN_CONFIG.exists() or ADMIN_CONFIG.is_symlink() else "web"
        PENDING.write_text(mode)
    mode = PENDING.read_text()
    if mode not in ("admin", "web"):
        raise SystemExit("初始化状态无效，请检查实例目录")
    if mode == "admin" and not private_file(ADMIN_CONFIG):
        raise SystemExit("请提供运行用户私有的 PI-LAS-config.yaml，权限设为 0600")
    if DATA.exists() and (not (DATA / "PG_VERSION").is_file() or not CONFIG.is_file()):
        raise SystemExit("首次部署资料不完整，请先检查备份")
    prepare_config(mode == "web")
    KEYS.mkdir(mode=0o700, exist_ok=True)
    if not DATA.exists():
        initialize_database()


def initialize_workspace():
    """首次建表和账号创建均成功后才提交标记，网关无需迁移程序。"""
    if INITIALIZED.is_file():
        return
    command = [RUNTIME / "bin/migrate", "-config"]
    if PENDING.read_text() == "admin":
        # 严格解析一份 YAML，禁止重复字段覆盖部署管理的数据库连接与原点。
        with tempfile.NamedTemporaryFile(dir=STATE) as first:
            first.write(CONFIG.read_bytes())
            first.write(ADMIN_CONFIG.read_bytes())
            first.flush()
            subprocess.run([*command, first.name, "-require-admin"], check=True)
    else:
        subprocess.run([*command, CONFIG], check=True)
    PENDING.rename(INITIALIZED)


def start_gateway():
    """网关按原有启动顺序只读校验结构，后台队列由网关统一管理。"""
    return subprocess.Popen([RUNTIME / "bin/server", "-config", CONFIG])


def serve():
    """仅把 Next.js 暴露到 3000，首次设置和后续登录共用同一网关。"""
    initialize()
    database = subprocess.Popen(
        [
            PG / "postgres",
            "-D",
            DATA,
            "-k",
            STATE,
            "-h",
            "",
            "-c",
            "log_min_error_statement=panic",
            "-c",
            "log_parameter_max_length_on_error=0",
        ]
    )
    gateway = None
    web = None
    try:
        for _ in range(450):
            if database.poll() is not None or stopping:
                raise SystemExit("数据库启动中断")
            if (STATE / ".s.PGSQL.5432").exists() and "ready" in (
                DATA / "postmaster.pid"
            ).read_text():
                break
            time.sleep(0.1)
        else:
            raise SystemExit("数据库未就绪")
        initialize_workspace()
        gateway = start_gateway()
        web = subprocess.Popen(
            [TOOLS / "node/bin/node", "server.js"],
            cwd=ROOT / "frontend/.next/standalone",
            env={
                "PATH": os.environ["PATH"],
                "PORT": "3000",
                "HOSTNAME": "0.0.0.0",
                "NODE_ENV": "production",
                "NEXT_TELEMETRY_DISABLED": "1",
            },
        )
        while not stopping:
            for name, process in (
                ("数据库", database),
                ("网关", gateway),
                ("控制台", web),
            ):
                if process.poll() is not None:
                    raise SystemExit(f"{name}异常退出")
            time.sleep(0.5)
    finally:
        stop(web)
        stop(gateway)
        stop(database)


def main():
    """同一私有目录只允许一个进程组持有，状态保存在仓库之外。"""
    if os.geteuid() == 0:
        raise SystemExit("请使用非 root 账号")
    os.umask(0o077)
    STATE.mkdir(mode=0o700, exist_ok=True)
    if (
        STATE.is_symlink()
        or STATE.stat().st_uid != os.getuid()
        or STATE.stat().st_mode & 0o077
    ):
        raise SystemExit("请检查实例私有目录权限")
    os.environ["PATH"] = str(TOOLS / "bin") + ":" + os.environ["PATH"]
    signal.signal(signal.SIGTERM, request_stop)
    signal.signal(signal.SIGINT, request_stop)
    with (STATE / "server.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        serve()


if __name__ == "__main__":
    main()
