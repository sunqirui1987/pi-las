"""在独立的临时 Compose 项目中验收刚构建的本地镜像，不复用部署目录或调用外部模型。"""

import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile
import urllib.error
import urllib.request


def verify(directory: Path, port: int) -> None:
    """初始化两次并重建网关。清理范围仅限本次随机项目及其新建卷。"""
    project = "pilas-check-" + secrets.token_hex(6)
    env = {k: v for k, v in os.environ.items() if not k.startswith(("PILAS_", "COMPOSE_"))}

    def compose(*args: str, capture: bool = False, stdin=None) -> bytes:
        """固定项目、文件和环境，避免命中开发数据库。"""
        return subprocess.run(
            ["docker", "compose", "-p", project, "-f", "compose.yaml", *args],
            cwd=directory, env=env, check=True, input=stdin,
            stdout=subprocess.PIPE if capture else None,
        ).stdout or b""

    def keys() -> bytes:
        """仅在内存比较网关加密材料的摘要，不打印私有值。"""
        return compose("exec", "-T", "api", "sh", "-ec",
                       "test $(id -u) != 0 && sha256sum /app/config.yaml.state/*.key",
                       capture=True)

    origin = f"http://127.0.0.1:{port}"
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({}),
        urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
    )

    def request(path: str, status: int, data=None, source=origin) -> bytes:
        """检查同源代理与认证状态，不在错误中回显账号、Cookie 或载荷。"""
        body = None if data is None else json.dumps(data).encode()
        req = urllib.request.Request(origin + path, data=body, headers={
            "Origin": source, "Content-Type": "application/json",
        })
        try:
            response = opener.open(req, timeout=15)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            if response.status != status:
                raise RuntimeError(f"{path} 预期 {status}，实际 {response.status}")
            return response.read()

    try:
        compose("up", "-d", "--wait", "--wait-timeout", "90", "postgres")
        for _ in range(2):
            compose("run", "--rm", "--no-deps", "migrate")
        compose("up", "-d", "--wait", "--wait-timeout", "120", "api", "web")
        request("/healthz", 204)
        request("/login", 200)
        request("/internal/datasets", 401)
        request("/v1/operators/poll", 401, {})
        request("/internal/auth/login", 403, {}, "https://wrong.invalid")
        # 仅解析本次生成的临时初始化文件中 JSON 编码的口令。
        text = (directory / "private/config.yaml").read_text(encoding="utf-8")
        password = json.loads(text.split("  password: ", 1)[1])
        request("/internal/auth/login", 200, {"email": "smoke@example.test", "password": password})
        request("/internal/auth/me", 200)
        request("/internal/datasets", 200)
        operators = request("/internal/operators", 200)
        if b"embodied_action_timeline" not in operators:
            raise RuntimeError("未找到代码登记的算子")
        compose("exec", "-T", "api", "ffmpeg", "-v", "error", "-f", "lavfi",
                "-i", "color=size=32x32", "-frames:v", "2", "-c:v", "libx264",
                "-fps_mode", "passthrough", "-movflags", "+faststart", "/tmp/test.mp4")
        before = keys()
        if len(before.splitlines()) != 3:
            raise RuntimeError("网关密钥数量错误")
        compose("up", "-d", "--force-recreate", "--no-deps", "--wait", "--wait-timeout", "90", "api")
        request("/internal/auth/me", 200)
        if keys() != before:
            raise RuntimeError("重建网关后密钥发生变化")

        # 只对脚本新建的随机项目销卷。恢复时去掉首位管理员配置，避免重新建号掩盖恢复失败。
        compose("stop", "web", "api")
        backup = compose("exec", "-T", "postgres", "pg_dump", "-U", "postgres",
                         "-Fc", "pilas", capture=True)
        compose("down", "--volumes")
        config = directory / "private/config.yaml"
        config.write_text(text.split("\nadmin:\n", 1)[0] + "\n", encoding="utf-8")
        subprocess.run(["tar", "-czf", "runtime.tar.gz", ".env", "private"], cwd=directory, check=True)
        (directory / "private").rename(directory / "original")
        (directory / ".env").rename(directory / "original.env")
        subprocess.run(["tar", "-xzf", "runtime.tar.gz"], cwd=directory, check=True)
        compose("up", "-d", "--wait", "--wait-timeout", "90", "postgres")
        compose("exec", "-T", "postgres", "pg_restore", "--exit-on-error",
                "--single-transaction", "--no-owner", "-U", "pilas", "-d", "pilas", stdin=backup)
        compose("run", "--rm", "--no-deps", "migrate")
        compose("up", "-d", "--wait", "--wait-timeout", "120", "api", "web")
        request("/internal/auth/me", 200)
        if keys() != before:
            raise RuntimeError("恢复备份后密钥发生变化")
        print("已验证迁移、代理、同源认证、算子清单、FFmpeg、网关重建和空卷恢复。")
    finally:
        compose("down", "--volumes", "--remove-orphans")


def main() -> None:
    """只复制公开的部署文件，临时生成随机账号和数据库密码。"""
    source = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="pilas-check-") as temp:
        directory = Path(temp)
        for name in ("compose.yaml", "init.py", "init-db.sql"):
            shutil.copyfile(source / name, directory / name)
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        subprocess.run(["python3", "init.py", "--email", "smoke@example.test", "--port", str(port)],
                       cwd=directory, check=True)
        verify(directory, port)


if __name__ == "__main__":
    main()
