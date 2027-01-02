"""仅使用本机同源控制台和客户接口。凭证不写入报告，不重定向或自动重发请求。"""

import getpass
import re
import subprocess
import sys
import time
import uuid
from contextlib import contextmanager

import requests

URL = "http://127.0.0.1:3000"


class Failure(Exception):
    """允许在终端显示的脱敏验收错误。"""


def require(ok, message):
    """检查真实回执，优化模式也不能跳过。"""
    if not ok:
        raise Failure(message)


def code(value):
    """只展示标准错误码，禁止打印响应正文。"""
    if isinstance(value, str) and re.fullmatch(r"[A-Z0-9_]{1,64}", value):
        return value
    return "UNKNOWN"


def poll(read, field, pending, success, seconds):
    """只轮询原编号，超时不重发可能计费的提交。"""
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        result = read()
        status = result[field]
        if status == success:
            return result
        if status not in pending:
            problem = result.get("failure") or result.get("code")
            raise Failure(f"状态 {code(status)}，错误 {code(problem)}")
        time.sleep(2)
    raise Failure("等待超时，原任务可能仍在运行，请核对报告中的编号，勿重复提交")


def instance_url():
    """从当前实例读取实际端口，只允许 Compose 发布到本机回环的控制台。"""
    address = subprocess.check_output(
        ["docker", "compose", "port", "web", "3000"], text=True
    ).strip()
    match = re.fullmatch(r"127[.]0[.]0[.]1:([0-9]{1,5})", address)
    require(match and 0 < int(match[1]) <= 65535, "无法确认实例控制台端口")
    return "http://" + address


class Gateway:
    """控制台 Cookie 和客户 Bearer 使用不同的连接。"""

    def __init__(self, *, installed=False):
        """禁止从代理配置或本地认证文件自动添加凭证。"""
        self.installed = installed
        self.url = instance_url() if installed else URL
        self.console = requests.Session()
        self.device = requests.Session()
        self.console.trust_env = False
        self.device.trust_env = False
        self.console.headers["Origin"] = self.url

    def health(self):
        """本机控制台必须能转发健康检查。"""
        try:
            response = self.console.get(
                self.url + "/healthz", timeout=5, allow_redirects=False
            )
            require(response.status_code == 204, "网关未就绪，请先启动工作台")
        except requests.RequestException as exc:
            raise Failure("无法连接工作台，请先执行 make run 或 pi-las start") from exc

    def call(self, path, body=None, *, method=None, secret=None):
        """单次请求，所有写入都分配独立幂等键。"""
        verb = method or ("GET" if body is None else "POST")
        client = self.console
        headers = {}
        if verb != "GET":
            headers["Idempotency-Key"] = uuid.uuid4().hex
        if secret is not None:
            require(path.startswith("/v1/captures/"), "设备凭证用途错误")
            client = self.device
            headers["Authorization"] = "Bearer " + secret
        else:
            require(path.startswith("/internal/"), "控制台请求路径错误")
        response = client.request(
            verb,
            self.url + path,
            json=body,
            headers=headers,
            timeout=(5, 600),
            allow_redirects=False,
        )
        if not 200 <= response.status_code < 300:
            try:
                error = code(response.json().get("code"))
            except (ValueError, AttributeError):
                error = "UNKNOWN"
            raise Failure(
                f"{verb} {path} 返回 HTTP {response.status_code}，错误 {error}"
            )
        if response.content:
            return response.json()

    @contextmanager
    def login(self):
        """使用当前操作者输入的管理员身份，结束后退出这次会话。"""
        profile = self.call(
            "/internal/auth/login",
            dict(
                email=input("平台管理员邮箱 > ").strip(),
                password=getpass.getpass("管理员密码 > "),
            ),
        )
        try:
            require(profile["role"] == "platform_admin", "需要平台管理员权限")
            yield
        finally:
            primary = sys.exc_info()[1]
            try:
                self.call("/internal/auth/logout", {})
            except Exception:
                if primary is None:
                    raise
                print("退出管理员会话失败，请核对登录状态。", file=sys.stderr)
            finally:
                self.console.close()
                self.device.close()

    @contextmanager
    def token(self, name):
        """只撤销本轮新建的临时 Key，撤销失败须提示人工处理。"""
        item = self.call("/internal/tokens", {"name": name})
        try:
            yield item
        finally:
            primary = sys.exc_info()[1]
            try:
                self.call("/internal/admin/tokens/" + item["id"], method="DELETE")
            except Exception as exc:
                notice = f"未能撤销本轮 Key，请在平台管理中撤销 {name}"
                if primary is None:
                    raise Failure(notice) from exc
                print(notice, file=sys.stderr)
