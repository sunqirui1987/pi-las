"""用独立主目录验证七牛部署的本地全链路，不访问模型和云存储。"""

import json
import os
import secrets
import subprocess
import sys
import tempfile
import time
from contextlib import contextmanager
from http.client import HTTPConnection, HTTPException
from pathlib import Path

ORIGIN = "https://pilas.example.test"


def request(path, status, data=None, cookie="", origin=ORIGIN):
    """通过控制台同源转发，错误只报告接口和状态码。"""
    connection = HTTPConnection("127.0.0.1", 3000, timeout=5)
    try:
        body = None if data is None else json.dumps(data).encode()
        headers = {"Origin": origin, "Content-Type": "application/json", "Cookie": cookie}
        connection.request("GET" if body is None else "POST", path, body, headers)
        response = connection.getresponse()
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
    # 设置临时 HOME 后再加载激活模块，避免接触部署者的私有目录。
    from deploy.qiniu import activate

    credentials = {"email": "admin@example.test", "password": secrets.token_hex(18)}
    with running():
        request("/login", 200)
        request("/internal/workflows", 401)
        request("/v1/operators/poll", 401, {})
        activate.activate(ORIGIN, **credentials)
        try:
            activate.activate(ORIGIN, **credentials)
        except SystemExit as error:
            if "已完成初始化" not in str(error):
                raise
        else:
            raise RuntimeError("重复初始化未被拒绝")
        # 公网请求实际经 HTTPS 进入七牛。此处只在隔离的回环链路中转发安全 Cookie。
        for _ in range(40):
            try:
                _, header = request("/internal/auth/login", 200, credentials)
                break
            except (OSError, HTTPException, RuntimeError):
                time.sleep(0.5)
        else:
            raise RuntimeError("绑定原点后登录失败")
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
        restored, _ = request("/internal/workflows/" + saved["workflow_id"], 200, cookie=cookie)
        if json.loads(restored) != saved or saved["graph"]["nodes"][0]["ref"] != node["ref"]:
            raise RuntimeError("重启后工作流数据不符")
    print("已验证健康检查、权限、管理员初始化、算子、工作流保存及重启恢复。")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="pilas-") as directory:
        os.environ["HOME"] = directory
        verify()
