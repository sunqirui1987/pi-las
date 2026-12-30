"""在同一个 Linux 实例内管理 PostgreSQL、网关和 Next.js，任一进程退出即收束其余服务。"""

import fcntl
import os
import signal
import subprocess
import time
from pathlib import Path

from activate import ROOT, RUNTIME, STATE, configuration, write_config

TOOLS = ROOT / ".pilas/tools"
PG = RUNTIME / "postgres/native/bin"
DATA = STATE / "data"
CONFIG = STATE / "config.yaml"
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


def initialize():
    """新建独立数据库集群，拒绝重置异常目录，不给应用角色超级用户权限。"""
    if DATA.exists():
        if not (DATA / "PG_VERSION").is_file() or not CONFIG.is_file():
            raise SystemExit("实例数据库或配置不完整，请先检查备份")
        return
    if CONFIG.exists() or (STATE / "initialized").exists() or (STATE / "active").exists():
        raise SystemExit("数据库目录缺失，拒绝重新初始化")
    subprocess.run(
        [
            PG / "initdb",
            "-D",
            DATA,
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
    # 与 Compose 首次建库职责一致。业务表只由 migrate 经 GORM 创建。
    subprocess.run(
        [PG / "postgres", "--single", "-D", DATA, "postgres"],
        check=True,
        input=b"CREATE ROLE pilas LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;\n"
        b"GRANT CREATE ON SCHEMA public TO pilas;\n",
    )
    # 未绑定前没有账号；公网请求不能通过控制台原点校验。
    write_config(configuration("https://unconfigured.invalid"))


def start_gateway():
    """网关按原有启动顺序只读校验结构，后台队列由网关统一管理。"""
    return subprocess.Popen([RUNTIME / "bin/server", "-config", CONFIG])


def serve():
    """仅把 Next.js 暴露到 3000，私有激活成功后重启网关以应用精确原点。"""
    initialize()
    launcher = STATE / "activate.py"
    if launcher.is_symlink():
        launcher.unlink()
    if not launcher.exists():
        launcher.symlink_to(Path(__file__).resolve().with_name("activate.py"))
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
        # 首次部署单独执行迁移。普通重启仅由网关检查，不能重建丢失的业务表。
        initialized = STATE / "initialized"
        if not initialized.exists():
            subprocess.run([RUNTIME / "bin/migrate", "-config", CONFIG], check=True)
            initialized.touch(mode=0o600)
        active = (STATE / "active").exists()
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
            for name, process in (("数据库", database), ("网关", gateway), ("控制台", web)):
                if process.poll() is not None:
                    raise SystemExit(f"{name}异常退出")
            if not active and (STATE / "active").exists():
                stop(gateway)
                gateway = start_gateway()
                active = True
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
    if STATE.is_symlink() or STATE.stat().st_uid != os.getuid() or STATE.stat().st_mode & 0o077:
        raise SystemExit("请检查实例私有目录权限")
    os.environ["PATH"] = str(TOOLS / "bin") + ":" + os.environ["PATH"]
    signal.signal(signal.SIGTERM, request_stop)
    signal.signal(signal.SIGINT, request_stop)
    with (STATE / "server.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        serve()


if __name__ == "__main__":
    main()
