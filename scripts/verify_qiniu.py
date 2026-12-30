"""用独立主目录验证七牛部署的本地全链路，不访问模型和云存储。"""

import json
import os
import secrets
import subprocess
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from http.client import HTTPConnection, HTTPException
from pathlib import Path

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
def running():
    """等待整套服务就绪，结束时验证前台进程能够响应 SIGTERM。"""
    server = subprocess.Popen(
        [sys.executable, Path(__file__).resolve().parents[1] / "deploy/qiniu/start.py"]
    )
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


def verify():
    """在临时数据库中初始化管理员，保存组合节点并在重启后回读。"""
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
    with running():
        # 重新启动后原设置码保持有效，竞争提交只允许一次成功。
        with ThreadPoolExecutor(max_workers=2) as pool:
            attempts = [
                pool.submit(request, setup, (204, 409, 429), payload) for _ in range(2)
            ]
            if [attempt.result() for attempt in attempts].count(204) != 1:
                raise RuntimeError("并发设置没有唯一成功结果")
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
            "ref": {"node_id": "object_actions", "version": 1},
            "x": 350,
            "y": 100,
        }
        edges = [{"from": "input", "to": "label"}, {"from": "label", "to": "output"}]
        graph = {"nodes": [node], "edges": edges}
        change = {"name": "部署验收", "revision": 0, "graph": graph}
        body, _ = request("/internal/workflows", 201, change, cookie)
        saved = json.loads(body)
    with running():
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
