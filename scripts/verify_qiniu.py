"""用独立主目录验证七牛部署的本地全链路，不访问模型和云存储。"""

import json
import os
import secrets
import shutil
import subprocess
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from http.client import HTTPConnection, HTTPException
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
START = ROOT / "deploy/qiniu/start.py"
ORIGIN = "https://pilas.example.test"


def request(
    path, status, data=None, cookie="", origin=ORIGIN, host="pilas.example.test"
):
    """通过控制台同源转发，错误只报告接口和状态码。"""
    connection = HTTPConnection("127.0.0.1", 3000, timeout=5)
    try:
        body = None if data is None else json.dumps(data).encode()
        headers = {
            "Origin": origin,
            "Host": host,
            "Sec-Fetch-Site": "same-origin",
            "X-Forwarded-Proto": "https",
            "Content-Type": "application/json",
            "Cookie": cookie,
        }
        connection.request("GET" if body is None else "POST", path, body, headers)
        response = connection.getresponse()
        if isinstance(status, tuple):
            if response.status not in status:
                raise RuntimeError(f"{path} 并发设置返回意外状态 {response.status}")
            return response.status
        if response.status != status:
            raise RuntimeError(f"{path} 预期 {status}，实际 {response.status}")
        return response.read(), response.getheader("Set-Cookie", "")
    finally:
        connection.close()


@contextmanager
def running(start=START):
    """等待整套服务就绪，结束时验证前台进程能够响应 SIGTERM。"""
    server = subprocess.Popen([sys.executable, start])
    try:
        for _ in range(120):
            if server.poll() is not None:
                raise RuntimeError("服务提前结束")
            try:
                request("/healthz", 204)
                break
            except (OSError, HTTPException, RuntimeError):
                time.sleep(0.5)
        else:
            raise RuntimeError("服务未就绪")
        yield
    finally:
        server.terminate()
        if server.wait(timeout=80) != 0:
            raise RuntimeError("服务未正常退出")


def runtime_without_migrate():
    """模拟重新发布，仅提供网关、运行依赖和启动脚本，排除初始化程序与样例。"""
    root = Path.home() / "release"
    start = root / "deploy/qiniu/start.py"
    start.parent.mkdir(parents=True)
    shutil.copyfile(START, start)
    (root / ".pilas/las/bin").mkdir(parents=True)
    for path in (
        "frontend",
        ".pilas/tools",
        ".pilas/las/postgres",
        ".pilas/las/bin/server",
    ):
        (root / path).symlink_to(ROOT / path)
    return start


def snapshot():
    """只在内存比较重新发布前后的配置和密钥。"""
    config = Path.home() / ".pi-las/config.yaml"
    keys = list(config.with_suffix(".yaml.state").glob("*.key"))
    if len(keys) != 3:
        raise RuntimeError("实例密钥数量错误")
    return {file.name: file.read_bytes() for file in [config, *keys]}


def reject_start(*sensitive):
    """部署失败必须停止，错误诊断不得包含私有资料。"""
    result = subprocess.run(
        [sys.executable, START], capture_output=True, timeout=30, check=False
    )
    if result.returncode == 0:
        raise RuntimeError("错误的部署资料未被拒绝")
    if any(value.encode() in result.stderr + result.stdout for value in sensitive):
        raise RuntimeError("部署失败日志泄露私有资料")


def verify_config():
    """以私有配置首次部署，验证配置修正、直接登录和重启复用。"""
    seed = Path.home() / "PI-LAS-config.yaml"
    credentials = {"email": "seed@example.test", "password": secrets.token_hex(18)}
    seed.write_text("admin:\n  password: " + json.dumps(credentials["password"]) + "\n")
    seed.chmod(0o600)
    reject_start(credentials["password"])
    if (Path.home() / ".pi-las/initialized").exists():
        raise RuntimeError("资料不全时错误提交了初始化标记")
    seed.write_text("admin: " + json.dumps({**credentials, "name": "Admin"}) + "\n")
    with running():
        state = snapshot()
        if (Path.home() / "PI-LAS-setup.txt").exists() or credentials[
            "password"
        ].encode() in state["config.yaml"]:
            raise RuntimeError("预配账号不应生成设置码或将密码写入网关配置")
        request("/internal/auth/setup", 405, {})
        request("/internal/auth/login", 200, credentials)
    seed.unlink()
    with running(runtime_without_migrate()):
        request("/internal/auth/login", 200, credentials)
        if state != snapshot():
            raise RuntimeError("重复部署改写了配置或密钥")
    directory = Path.home() / ".pi-las"
    key = directory / "config.yaml.state/kodo.key"
    key.unlink()
    reject_start()
    if key.exists():
        raise RuntimeError("密钥缺失后生成了替代材料")
    (directory / "config.yaml").unlink()
    reject_start()
    if (directory / "config.yaml").exists():
        raise RuntimeError("配置丢失后重新部署了工作台")
    print("已验证预配管理员、失败重试、免初始化重启和持久化资料缺失保护。")


def verify():
    """在临时数据库中初始化管理员，保存算子节点并在重启后回读。"""
    credentials = {"email": "admin@example.test", "password": secrets.token_hex(18)}
    setup = "/internal/auth/setup"
    with running():
        request("/login", 200)
        request("/internal/workflows", 401)
        request("/v1/operators/poll", 401, {})
        code_file = Path.home() / "PI-LAS-setup.txt"
        code = code_file.read_text().strip()
        if len(code) != 32 or code_file.stat().st_mode & 0o077:
            raise RuntimeError("设置码文件格式或权限错误")
        if code in (Path.home() / ".pi-las/config.yaml").read_text():
            raise RuntimeError("网关配置不应包含明文设置码")
        payload = {**credentials, "code": code}
        status, _ = request(setup, 200)
        if json.loads(status) != {"required": True}:
            raise RuntimeError("首次启动应只返回待设置状态")
        request(setup, 403, payload, origin="https://wrong.invalid")
        request(setup, 403, {**credentials, "code": "invalid"})
        request(setup, 400, {**payload, "password": "short"})
        initial = snapshot()
    release = runtime_without_migrate()
    with running(release):
        # 重新启动后原设置码保持有效，竞争提交只允许一次成功。
        with ThreadPoolExecutor(max_workers=2) as pool:
            attempts = [
                pool.submit(request, setup, (204, 409), payload) for _ in range(2)
            ]
            if [attempt.result() for attempt in attempts].count(204) != 1:
                raise RuntimeError("并发设置没有唯一成功结果")
    # 模拟设置已提交但浏览器未完成登录，重启后必须直接使用原密码。
    with running(release):
        request(setup, 409, {**payload, "password": secrets.token_hex(18)})
        request(
            "/internal/auth/login",
            401,
            {},
            origin="https://custom.example.test:8443",
            host="custom.example.test:8443",
        )
        _, header = request("/internal/auth/login", 200, credentials)
        if "Secure" not in header or "HttpOnly" not in header:
            raise RuntimeError("会话 Cookie 缺少保护")
        cookie = header.split(";", 1)[0]
        request("/internal/auth/login", 403, {}, origin="https://wrong.invalid")
        operators, _ = request("/internal/operators", 200, cookie=cookie)
        if b"embodied_action_timeline" not in operators:
            raise RuntimeError("找不到已登记的算子")
        node = {
            "id": "label",
            "ref": {"node_id": "system:embodied_action_timeline", "version": 2},
            "x": 350,
            "y": 100,
        }
        edges = [{"from": "input", "to": "label"}, {"from": "label", "to": "output"}]
        graph = {"nodes": [node], "edges": edges}
        change = {"name": "部署验收", "revision": 0, "graph": graph}
        body, _ = request("/internal/workflows", 201, change, cookie)
        saved = json.loads(body)
    with running(release):
        if snapshot() != initial:
            raise RuntimeError("网页设置或重启改变了配置和密钥")
        status, _ = request(setup, 200)
        if json.loads(status) != {"required": False}:
            raise RuntimeError("重启后重新开放了管理员设置")
        request(setup, 409, payload)
        restored, _ = request(
            "/internal/workflows/" + saved["workflow_id"], 200, cookie=cookie
        )
        if (
            json.loads(restored) != saved
            or saved["graph"]["nodes"][0]["ref"] != node["ref"]
        ):
            raise RuntimeError("重启后工作流数据不符")
    print(
        "已验证健康检查、权限、同源及跨原点检查、管理员并发设置、算子、工作流保存及重启恢复。"
    )


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="pilas-") as directory:
        os.environ["HOME"] = directory
        verify()
    with tempfile.TemporaryDirectory(prefix="pilas-") as directory:
        os.environ["HOME"] = directory
        verify_config()
