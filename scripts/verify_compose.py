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
    project = "pi-las-" + secrets.token_hex(8)
    env = {
        k: v for k, v in os.environ.items() if not k.startswith(("PILAS_", "COMPOSE_"))
    }

    command = ["docker", "compose", "-p", project, "-f", "docker-compose.yml"]
    env["PILAS_PORT"] = str(port)
    # 使用本次构建通过验收后将发布的镜像，禁止测试阶段从 GHCR 拉取旧版本。
    env["PILAS_REGISTRY"] = "pi-las"
    env["PILAS_TAG"] = os.getenv("PILAS_VERIFY_TAG", "local")

    # 管理命令从部署目录读取实例身份，不继承验收进程的环境覆盖。
    tag = env["PILAS_TAG"]
    if tag == "local":
        # 未发布镜像只有 local 标签，在临时清单中绑定它，不放宽安装器版本校验。
        manifest = directory / "docker-compose.yml"
        manifest.write_text(manifest.read_text().replace("${PILAS_TAG:-local}", "local"))
        tag = "v0.0.0-test"
    (directory / ".env").write_text(
        f"COMPOSE_PROJECT_NAME={project}\nPILAS_PORT={port}\n"
        f"PILAS_REGISTRY=pi-las\nPILAS_TAG={tag}\n"
    )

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

    replacement = secrets.token_hex(2) + "简# '\"$:"

    def panel(action: str, *answers: str, fails: bool = False) -> bytes:
        """在临时项目执行真实命令，不把输入或可能含口令的错误写进验收日志。"""
        result = subprocess.run(
            [directory / "bin/pi-las", action],
            cwd=directory.parent,
            env=env,
            input=("\n".join(answers) + "\n").encode(),
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=210,
        )
        for value in (password, replacement):
            if value.encode() in result.stdout:
                raise RuntimeError(f"{action} 回显了密码")
        if (result.returncode != 0) != fails:
            raise RuntimeError(f"{action} 返回意外状态 {result.returncode}")
        return result.stdout

    def verify_recovery() -> None:
        """真实容器验证无原密码恢复，旧会话失效，邮箱及密码同步变化。"""
        login = "/internal/auth/login"
        changed = "recovered@example.test"
        panel("doctor")
        panel("stats")
        # 仅在内存比较摘要，拒绝配置内容或原始连接串进入验收日志。
        fingerprint = ("exec", "-T", "api", "sha256sum", "/config/config.yaml")
        before = compose(*fingerprint, capture=True)
        shown = panel("9")
        if b"postgres://" in shown or "已隐藏".encode() not in shown or b"concurrency:" not in shown:
            raise RuntimeError("配置展示未正确脱敏或缺少任务并发设置")
        if before != compose(*fingerprint, capture=True):
            raise RuntimeError("只读配置操作修改了文件")
        request(login, 200, {"email": email, "password": password})
        mismatch = panel("admin", "", "", replacement, password, fails=True)
        if "两次输入的新密码不一致".encode() not in mismatch:
            raise RuntimeError("管理员恢复未提示两次密码不一致")
        invalid = panel("admin", "", "invalid-email", replacement, replacement, "y", fails=True)
        if "新管理员邮箱格式不正确".encode() not in invalid:
            raise RuntimeError("管理员恢复未展示邮箱校验错误")
        request("/internal/auth/me", 200)
        panel("8", "", changed, replacement, replacement, "y")
        request("/internal/auth/me", 401)
        request(login, 401, {"email": email, "password": password})
        request(login, 401, {"email": changed, "password": password})
        request(login, 200, {"email": changed, "password": replacement})
        panel("admin", changed, email, password, password, "y")
        request("/internal/auth/me", 401)
        logs = compose("logs", "api", "web", capture=True)
        if any(value.encode() in logs for value in (password, replacement)):
            raise RuntimeError("管理员密码出现在服务日志")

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
        admin("    ", expect_failure=True)
        admin(password)
        admin(secrets.token_hex(18))
        verify_recovery()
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
        panel("uninstall", "y")
        if compose("ps", "-aq", capture=True):
            raise RuntimeError("卸载后容器仍存在")
        panel("reinstall", "y")
        request("/internal/auth/me", 200)
        if keys() != before:
            raise RuntimeError("重装未复用网关密钥")
        panel("purge", project, "y")
        if not list(directory.glob("backup.*/pilas.dump")):
            raise RuntimeError("删除前未保留备份")
        volumes = subprocess.check_output(
            ["docker", "volume", "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"],
            env=env,
        )
        if volumes:
            raise RuntimeError("删除后仍有本项目卷")
        # 使用独立空卷验证预配管理员，无需再运行交互命令。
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
            "已验证 Compose 预配管理员、配置复用、失败重试、普通启动、代理、同源认证、算子清单、FFmpeg、网关重建、空卷恢复、管理员终端恢复、卸载重装与数据卷删除。"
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
