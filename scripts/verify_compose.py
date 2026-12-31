"""在独立的临时 Compose 项目中验收刚构建的本地镜像，不复用部署目录或调用外部模型。"""

import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import tempfile
import urllib.error
import urllib.request

from deploy.docker.package import installer


def verify(directory: Path, port: int) -> None:
    """验证首次迁移失败重试、普通启动与网关重建。清理范围仅限本次随机项目及其新建卷。"""
    project = "pilas-check-" + secrets.token_hex(6)
    env = {
        k: v for k, v in os.environ.items() if not k.startswith(("PILAS_", "COMPOSE_"))
    }

    command = ["docker", "compose", "-p", project, "-f", "docker-compose.yml"]
    env["PILAS_PORT"] = str(port)
    # 使用本次构建通过验收后将发布的镜像，禁止测试阶段从 GHCR 拉取旧版本。
    env["PILAS_REGISTRY"] = "pi-las"
    env["PILAS_TAG"] = os.getenv("PILAS_VERIFY_TAG", "local")

    def compose(*args: str, capture: bool = False, stdin=None) -> bytes:
        """固定项目、文件和环境，避免命中开发数据库。"""
        return (
            subprocess.run(
                [*command, *args],
                cwd=directory,
                env=env,
                check=True,
                input=stdin,
                stdout=subprocess.PIPE if capture else None,
            ).stdout
            or b""
        )

    def keys() -> bytes:
        """仅在内存比较网关加密材料的摘要，不打印私有值。"""
        return compose(
            "exec",
            "-T",
            "api",
            "sh",
            "-ec",
            "test $(id -u) != 0 && sha256sum /config/config.yaml.state/*.key",
            capture=True,
        )

    origin = f"http://127.0.0.1:{port}"
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({}),
        urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
    )

    def request(
        path: str, status: int, data=None, source=origin, *, host=None
    ) -> bytes:
        """检查同源代理与认证状态，不在错误中回显账号、Cookie 或载荷。"""
        body = None if data is None else json.dumps(data).encode()
        req = urllib.request.Request(
            origin + path,
            data=body,
            headers={
                "Origin": source,
                "Content-Type": "application/json",
            },
        )
        if host:
            req.add_header("Host", host)
            req.add_header("Sec-Fetch-Site", "same-origin")
        try:
            response = opener.open(req, timeout=15)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            if response.status != status:
                raise RuntimeError(f"{path} 预期 {status}，实际 {response.status}")
            return response.read()

    password = secrets.token_hex(18) + "简# '\"$:"
    email = "smoke@example.test"

    def admin(value: str, *, expect_failure: bool = False) -> None:
        """口令只经标准输入传递，失败时也不把命令输出带入测试日志。"""
        data = f"{email}\n{value}\n{value}\n".encode()
        result = subprocess.run(
            [*command, "run", "--rm", "-T", "admin"],
            cwd=directory,
            env=env,
            input=data,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        )
        if value.encode() in result.stdout:
            raise RuntimeError("部署输出包含管理员密码")
        if (result.returncode != 0) != expect_failure:
            raise RuntimeError(f"管理员设置返回意外状态 {result.returncode}")

    def launch() -> None:
        """使用标准 Compose 启动全部服务，并等待控制台代理健康。"""
        compose("up", "-d", "--wait", "--wait-timeout", "120")

    try:
        # 仅在临时项目替换迁移入口，验证失败时不开放应用，修复后可直接重试。
        manifest = directory / "docker-compose.yml"
        original = manifest.read_text(encoding="utf-8")
        broken = original.replace(
            "\n  migrate:\n", '\n  migrate:\n    entrypoint: ["/bin/false"]\n'
        )
        manifest.write_text(broken, encoding="utf-8")
        try:
            launch()
        except subprocess.CalledProcessError:
            if not compose(
                "ps", "-a", "--status", "exited", "-q", "migrate", capture=True
            ):
                raise RuntimeError("未执行预期失败的迁移容器")
            if compose("ps", "-q", "api", "web", capture=True):
                raise RuntimeError("迁移失败后仍启动了应用")
        else:
            raise RuntimeError("迁移失败后仍报告启动成功")
        finally:
            manifest.write_text(original, encoding="utf-8")
        launch()
        admin("too-short", expect_failure=True)
        admin(password)
        admin(secrets.token_hex(18))
        compose(
            "exec",
            "-T",
            "api",
            "sh",
            "-ec",
            "test ! -w /config/config.yaml && ! grep -q '^admin:' /config/config.yaml",
        )
        request("/healthz", 204)
        request("/login", 200)
        request("/internal/datasets", 401)
        request("/v1/operators/poll", 401, {})
        setup = "/internal/auth/setup"
        if json.loads(request(setup, 200)) != {"required": False}:
            raise RuntimeError("Compose 不应开放管理员设置")
        request(setup, 405, {})
        request("/internal/auth/login", 403, {}, "https://wrong.invalid")
        # Next.js 以入口 Host 覆写转发主机；只改变 Origin 或端口仍须拒绝。
        local = f"localhost:{port}"
        request("/internal/auth/login", 401, {}, f"http://{local}", host=local)
        request("/internal/auth/login", 403, {}, origin, host=local)
        request(
            "/internal/auth/login",
            401,
            {},
            "https://las.example.test",
            host="las.example.test",
        )
        request(
            "/internal/auth/login",
            200,
            {"email": "smoke@example.test", "password": password},
        )
        request("/internal/auth/me", 200)
        request("/internal/datasets", 200)
        operators = request("/internal/operators", 200)
        if b"embodied_action_timeline" not in operators:
            raise RuntimeError("未找到代码登记的算子")
        compose(
            "exec",
            "-T",
            "api",
            "ffmpeg",
            "-v",
            "error",
            "-f",
            "lavfi",
            "-i",
            "color=size=32x32",
            "-frames:v",
            "2",
            "-c:v",
            "libx264",
            "-fps_mode",
            "passthrough",
            "-movflags",
            "+faststart",
            "/tmp/test.mp4",
        )
        # 自定义并发度必须在后续部署时原样保留。
        compose(
            "run",
            "--rm",
            "--no-deps",
            "--entrypoint",
            "sh",
            "prepare",
            "-ec",
            "sed -i 's/concurrency: 4/concurrency: 3/' /config/config.yaml && chown 10001:10001 /config/config.yaml",
        )
        before = keys()
        if len(before.splitlines()) != 3:
            raise RuntimeError("网关密钥数量错误")
        compose("down")
        launch()
        compose(
            "exec", "-T", "api", "grep", "-q", "concurrency: 3", "/config/config.yaml"
        )
        if b"migration.started" in compose("logs", "migrate", capture=True):
            raise RuntimeError("已初始化的工作台重复迁移")
        request("/internal/auth/me", 200)
        compose(
            "up",
            "-d",
            "--force-recreate",
            "--no-deps",
            "--wait",
            "--wait-timeout",
            "90",
            "api",
        )
        request("/internal/auth/me", 200)
        if keys() != before:
            raise RuntimeError("重建网关后密钥发生变化")

        # 只对脚本新建的随机项目销卷。空卷恢复时另外恢复密钥，数据库口令由新卷生成。
        compose("stop", "web", "api")
        backup = compose(
            "exec",
            "-T",
            "postgres",
            "pg_dump",
            "-U",
            "postgres",
            "-Fc",
            "pilas",
            capture=True,
        )
        key_archive = compose(
            "run",
            "--rm",
            "--no-deps",
            "-T",
            "--entrypoint",
            "tar",
            "prepare",
            "-C",
            "/keys",
            "-cf",
            "-",
            ".",
            capture=True,
        )
        compose("down", "--volumes")
        compose("up", "-d", "--wait", "--wait-timeout", "90", "postgres")
        compose(
            "exec",
            "-T",
            "postgres",
            "pg_restore",
            "--exit-on-error",
            "--single-transaction",
            "--no-owner",
            "-U",
            "pilas",
            "-d",
            "pilas",
            stdin=backup,
        )
        compose(
            "run",
            "--rm",
            "--no-deps",
            "-T",
            "--entrypoint",
            "tar",
            "prepare",
            "-C",
            "/keys",
            "-xf",
            "-",
            stdin=key_archive,
        )
        launch()
        request("/internal/auth/me", 200)
        if keys() != before:
            raise RuntimeError("恢复备份后密钥发生变化")
        # 使用独立空卷验证预配管理员，无需再运行交互命令。
        compose("down", "--volumes")
        seed = directory / "initial/config.yaml"
        seed.write_text(
            "admin:\n  name: Admin\n  email: smoke@example.test\n  password: "
            + json.dumps(password)
            + "\n",
            encoding="utf-8",
        )
        # 临时项目父目录仅测试用户可进入，容器中的非特权用户需有只读权限。
        seed.chmod(0o644)
        launch()
        seed.unlink()
        request(
            "/internal/auth/login",
            200,
            {"email": "smoke@example.test", "password": password},
        )
        if password.encode() in compose("logs", "migrate", "api", capture=True):
            raise RuntimeError("预配管理员密码出现在服务日志")
        # 配置卷受损不能触发重新生成，更不能在原数据库上再次初始化。
        compose("down")
        compose(
            "run",
            "--rm",
            "--no-deps",
            "--entrypoint",
            "rm",
            "prepare",
            "/config/config.yaml",
        )
        try:
            compose("run", "--rm", "--no-deps", "prepare")
        except subprocess.CalledProcessError:
            compose(
                "run",
                "--rm",
                "--no-deps",
                "--entrypoint",
                "test",
                "prepare",
                "!",
                "-e",
                "/config/config.yaml",
            )
        else:
            raise RuntimeError("已有数据库缺配置未停止")
        print(
            "已验证 Compose 预配管理员、配置复用、失败重试、普通启动、代理、同源认证、算子清单、FFmpeg、网关重建和空卷恢复。"
        )
    finally:
        compose("down", "--volumes", "--remove-orphans")


def main() -> None:
    """通过发布安装脚本生成真实部署目录，仅为本次验收分配独立项目和端口。"""
    with tempfile.TemporaryDirectory(prefix="pilas-check-") as temp:
        subprocess.run(
            ["bash", "-s", "--", "--install-only"],
            input=installer("sunqirui1987/pi-las", "v0.0.0-test"),
            text=True,
            cwd=temp,
            check=True,
        )
        directory = Path(temp) / "pi-las"
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        verify(directory, port)


if __name__ == "__main__":
    main()
