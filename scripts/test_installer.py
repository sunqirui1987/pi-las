"""验证发布脚本的管道输入、版本绑定和失败边界。实际容器由 verify_compose 验收。"""

import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

from deploy.docker.package import installer, SOURCE

VERSION = "v1.2.3-rc.1"


class InstallerTest(unittest.TestCase):
    """每个用例从空目录运行安装脚本，不触碰宿主机已有的 Compose 项目。"""

    def setUp(self):
        """隔离当前目录和 Compose 变量，模拟 wget 通过标准输入提供脚本。"""
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.target = self.root / "pi-las"
        self.script = installer("example/pi-las", VERSION)
        self.env = {
            key: value
            for key, value in os.environ.items()
            if not key.startswith(("PILAS_", "COMPOSE_"))
        }
        self.env["PILAS_BIN_DIR"] = str(self.root / "commands-bin")

    def execute(self, *args, script=None):
        """捕获退出状态以及提示，非交互测试不得读取用户的控制终端。"""
        return subprocess.run(
            ["bash", "-s", "--", *args],
            input=self.script if script is None else script,
            text=True,
            cwd=self.root,
            env=self.env,
            capture_output=True,
        )

    def test_release(self):
        """实际解析生成的 Compose，验证版本、挂载内容与回环端口。"""
        result = self.execute("--install-only")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            (self.target / "docker-compose.yml").read_bytes(),
            (SOURCE / "compose.yaml").read_bytes(),
        )
        self.assertFalse((self.target / "initial/config.yaml").exists())
        config = json.loads(
            subprocess.check_output(
                [
                    "docker",
                    "compose",
                    "--profile",
                    "tools",
                    "config",
                    "--format",
                    "json",
                ],
                cwd=self.target,
                env=self.env,
            )
        )
        self.assertRegex(config["name"], r"^pi-las-[0-9a-f]{16}$")
        services = config["services"]
        for service in ("admin", "migrate", "api", "web"):
            image = "web" if service == "web" else "api"
            self.assertNotIn("build", services[service])
            self.assertEqual(
                services[service]["image"], f"ghcr.io/example/pi-las-{image}:{VERSION}"
            )
        self.assertEqual(services["web"]["ports"][0]["host_ip"], "127.0.0.1")
        for service in services.values():
            for mount in service.get("volumes", []):
                if mount["type"] == "bind":
                    self.assertTrue(Path(mount["source"]).exists())

    def test_release_offline(self):
        """版本附件固定发布内容，禁用网络仍可生成实例和管理命令。"""
        wget = self.root / "wget"
        wget.write_text("#!/bin/sh\nexit 1\n")
        wget.chmod(0o700)
        self.env["PATH"] = f"{self.root}:{os.environ['PATH']}"
        result = self.execute("--install-only")
        self.assertEqual(result.returncode, 0, result.stderr)
        command = self.target / "bin/pi-las"
        self.assertTrue(os.access(command, os.X_OK))
        self.assertIn("repository=example/pi-las", command.read_text())
        self.assertFalse((self.root / "commands-bin").exists())

    def test_checkout(self):
        """仓库脚本直接读取指定标签的部署文件，下载中断后能在原路径重试。"""
        script = (SOURCE.parents[1] / "install.sh").read_text()
        wget = self.root / "wget"
        wget.write_text(
            """#!/bin/bash
set -eu
target=${@: -2:1}
url=${@: -1}
base="https://raw.githubusercontent.com/sunqirui1987/pi-las/$PILAS_VERSION/deploy/docker/"
[[ $url == "$base"* ]]
name=${url#"$base"}
if [[ $name == "$FAIL_FILE" ]]; then
    exit 4
fi
cp "$SOURCE/$name" "$target"
"""
        )
        wget.chmod(0o700)
        self.env.update(
            PATH=f"{self.root}:{os.environ['PATH']}",
            SOURCE=str(SOURCE),
            PILAS_VERSION=VERSION,
            FAIL_FILE="admin.sh",
        )
        result = self.execute("--install-only", script=script)
        self.assertEqual(result.returncode, 4, result.stderr)
        self.assertFalse(self.target.exists())
        self.assertEqual(list(self.root.glob("pi-las.install.*")), [])
        self.env["FAIL_FILE"] = ""
        result = self.execute("--install-only", script=script)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(f"PILAS_TAG={VERSION}", (self.target / ".env").read_text())
        self.assertEqual(
            (self.target / "docker-compose.yml").read_bytes(),
            (SOURCE / "compose.yaml").read_bytes(),
        )

    def test_incomplete_or_conflicting_install(self):
        """截断、非法参数和已有目录均不能覆盖安装文件。"""
        self.assertNotEqual(self.execute(script=self.script[:-2]).returncode, 0)
        self.assertNotEqual(self.execute("--unknown").returncode, 0)
        self.assertFalse(self.target.exists())
        self.target.mkdir()
        config = self.target / ".env"
        config.write_text("preserve")
        self.assertNotEqual(self.execute("--install-only").returncode, 0)
        self.assertEqual(config.read_text(), "preserve")

    def test_start(self):
        """使用 Docker 命令替身验证 Compose 预检、启动顺序和拉取失败后的文件保留。"""
        docker = self.root / "docker"
        docker.write_text(
            """#!/bin/sh
set -eu
echo "$*" >> "$DOCKER_LOG"
case "$1 $2" in
    'compose version')
        version=${TEST_COMPOSE_VERSION-Docker Compose version v2.30.3-desktop.1}
        if [ "$#" -ne 2 ] || [ -z "$version" ]; then
            echo 'Docker CLI 未加载 Compose 插件' >&2
            exit 1
        fi
        echo "$version"
        ;;
    'info --format')
        echo linux/x86_64
        ;;
    'compose pull')
        exit "$PULL_STATUS"
        ;;
esac
"""
        )
        docker.chmod(0o700)
        version_log = self.root / "version-check"
        self.env.update(
            PATH=f"{docker.parent}:{os.environ['PATH']}",
            DOCKER_LOG=str(version_log),
        )
        for version, message in (
            ("", "安装或启用 Docker Compose 插件"),
            ("Docker Compose version v2.29.0", "需要 Docker Compose v2.30"),
            ("unknown", "无法识别 Docker Compose 版本"),
        ):
            with self.subTest(version=version):
                self.env["TEST_COMPOSE_VERSION"] = version
                result = self.execute()
                self.assertEqual(result.returncode, 1)
                self.assertIn(message, result.stderr)
                self.assertFalse(self.target.exists())
                self.assertEqual(version_log.read_text().splitlines(), ["compose version"])
                version_log.unlink()
        del self.env["TEST_COMPOSE_VERSION"]
        for status in ("1", "0"):
            with self.subTest(status=status):
                self.root = docker.parent / status
                self.root.mkdir()
                log = self.root / "commands"
                self.env.update(
                    DOCKER_LOG=str(log),
                    PULL_STATUS=status,
                )
                result = self.execute()
                self.assertEqual(result.returncode, int(status), result.stderr)
                calls = log.read_text().splitlines()
                self.assertIn("compose pull postgres api web", calls)
                self.assertTrue((self.root / "pi-las/.env").is_file())
                if status == "1":
                    self.assertEqual(calls[-1], "compose pull postgres api web")
                else:
                    self.assertEqual(
                        calls[-1], "compose up -d --wait --wait-timeout 180"
                    )
                    self.assertIn("docker compose run --rm admin", result.stdout)

    def prepare_panel(self):
        """隔离发布查询、Docker 与锁，实例目录外的调用必须定位到本次安装。"""
        self.env.update(
            PATH=f"{self.root}:{os.environ['PATH']}",
            SOURCE=str(SOURCE),
            DOCKER_LOG=str(self.root / "docker.log"),
            RELEASE_SHA="a" * 40,
        )
        keys = self.root / "keys"
        keys.mkdir()
        for name in ("model.key", "las.key", "storage.key"):
            (keys / name).write_text("test")
        self.env["KEYS"] = str(keys)
        commands = {
            "flock": 'exit "${LOCK_STATUS:-0}"',
            "wget": r"""
url=${@: -1}
case "$url" in
    *'/actions/workflows/docker.yml/runs?branch=main&event=push&status=success&per_page=1')
        printf '{"workflow_runs":[{"head_sha":"%s"}]}\n' "$RELEASE_SHA"
        ;;
    */commits/main)
        echo "$RELEASE_SHA"
        ;;
    */compare/*)
        printf '{"status":"%s"}\n' "${RELATION:-ahead}"
        ;;
    *)
        base="https://raw.githubusercontent.com/sunqirui1987/pi-las/$RELEASE_SHA/deploy/docker/"
        [[ $url == "$base"* ]]
        cp "$SOURCE/${url#"$base"}" "${@: -2:1}"
        ;;
esac
""",
            "docker": r"""
echo "$*" >> "$DOCKER_LOG"
case "$1 $2" in
    'compose version')
        echo "Docker Compose version 2.40.3+ds1-0ubuntu1"
        ;;
    'info --format')
        echo linux/amd64
        ;;
    'compose pull')
        exit "${PULL_STATUS:-0}"
        ;;
    'volume inspect')
        volume=${@: -1}
        echo "${VOLUME_OWNER:-${volume%_*}}/${volume##*_}"
        ;;
    'compose exec')
        if [[ $* == *'api python3 -' ]]; then
            cat >/dev/null
        elif [[ $* == *'web node'* ]]; then
            cat >/dev/null
            exit "${WEB_STATUS:-0}"
        elif [[ $* == *pg_isready* ]]; then
            exit "${DB_STATUS:-0}"
        elif [[ $* == *pg_dump* ]]; then
            echo database
        else
            grep -qx database
        fi
        ;;
    'compose run')
        if [[ $* == *'admin recover-admin' ]]; then
            cat >/dev/null
            exit "${RECOVERY_STATUS:-0}"
        elif [[ $* == *'tar prepare'* ]]; then
            tar -C "$KEYS" -cf - .
        else
            exit "${MIGRATE_STATUS:-0}"
        fi
        ;;
    'compose up')
        exit "${START_STATUS:-0}"
        ;;
    'compose ps')
        pwd
        ;;
esac
""",
        }
        for name, body in commands.items():
            command = self.root / name
            command.write_text("#!/bin/bash\nset -eu\n" + body + "\n")
            command.chmod(0o700)
        result = self.execute(script=(SOURCE.parents[1] / "install.sh").read_text())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.command = self.root / "commands-bin/pi-las"
        self.assertTrue(self.command.is_symlink())
        self.log = self.root / "docker.log"
        self.log.write_text("")
        self.env["RELEASE_SHA"] = "b" * 40

    def panel(self, *args, keys=""):
        """从部署目录外输入菜单选项，限制运行时间以防 EOF 无法退出。"""
        return subprocess.run(
            [self.command, *args],
            input=keys,
            text=True,
            capture_output=True,
            cwd=self.root,
            env=self.env,
            timeout=15,
        )

    def test_menu(self):
        """菜单复用直接命令，取消中断性操作后服务和私有设置保持不变。"""
        self.prepare_panel()
        with (self.target / ".env").open("a") as settings:
            settings.write("PILAS_PORT=14000\nSECRET=private-test-value\n")
        result = self.panel(keys="1\n3\nn\n4\nn\n7\nn\n0\n")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("工作台管理", result.stdout)
        self.assertIn("14000/login", result.stdout)
        self.assertIn(str(self.target.resolve()), result.stdout)
        self.assertNotIn("private-test-value", result.stdout)
        self.assertEqual(result.stdout.count("已取消"), 3)
        self.assertNotIn("stop", self.log.read_text())
        self.assertNotIn("pull", self.log.read_text())
        self.assertEqual(self.panel("invalid").returncode, 2)
        self.assertEqual(self.panel("2").returncode, 0)
        self.assertIn("compose up -d --wait", self.log.read_text())
        self.assertEqual(self.panel().returncode, 0)

    def test_recovery_prompts(self):
        """确认失败或输入不一致时不执行恢复，凭证只经标准输入传入。"""
        self.prepare_panel()
        password = "test-$-value'!#"
        email = "new-admin@example.test"
        form = f"\n{email}\n{password}\n"
        for suffix in ("different\n", password + "\nn\n", password + "\n"):
            self.assertNotEqual(self.panel("admin", keys=form + suffix).returncode, 0)
            self.assertEqual(self.log.read_text(), "")
        result = self.panel(keys="8\n" + form + password + "\ny\n0\n")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("管理员登录信息已更新", result.stdout)
        self.assertNotIn("账号管理", result.stdout)
        self.assertNotIn("首位管理员", result.stdout)
        calls = self.log.read_text()
        self.assertEqual(calls.strip(), "compose run --rm --no-deps -T admin recover-admin")
        self.assertNotIn(password, calls + result.stdout + result.stderr)
        self.assertNotIn(email, calls)
        self.env["RECOVERY_STATUS"] = "1"
        result = self.panel("admin", keys=form + password + "\ny\n")
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("已更新", result.stdout)
        for action in ("users", "passwd", "add-user", "reset-password", "disable-user", "enable-user", "add-admin"):
            self.assertEqual(self.panel(action).returncode, 2)

    def test_diagnostics(self):
        """自检汇总故障，其他诊断保持只读且仅面向当前项目。"""
        self.prepare_panel()
        for operation in ("9", "16", "17", "18", "19", "20"):
            self.assertEqual(self.panel(operation).returncode, 0)
        self.env["DB_STATUS"] = "1"
        result = self.panel("doctor")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("数据库未就绪", result.stderr)
        self.assertIn("控制台和网关健康检查通过", result.stdout)
        calls = self.log.read_text()
        self.assertIn("compose exec -T api python3 -", calls)
        self.assertIn("compose stats --no-stream", calls)
        self.assertIn("compose logs --tail=50 web", calls)
        self.assertNotIn("compose up", calls)

    def test_maintenance_guards(self):
        """菜单和直接入口均可取消，卸载和重装始终保留卷。"""
        self.prepare_panel()
        for action in ("21", "uninstall", "23", "delete"):
            self.assertNotEqual(self.panel(action, keys="n\n").returncode, 0)
        self.assertEqual(self.log.read_text(), "")
        self.assertEqual(self.panel("22", keys="y\n").returncode, 0)
        self.assertEqual(self.panel("reinstall", keys="y\n").returncode, 0)
        calls = self.log.read_text()
        self.assertIn("compose down\n", calls)
        self.assertIn("compose up -d --force-recreate", calls)
        self.assertNotIn("volume rm", calls)
        self.assertNotIn("--volumes", calls)

    def test_purge_guards(self):
        """项目名、二次确认、卷归属或备份不匹配时拒绝删除。"""
        self.prepare_panel()
        settings = (self.target / ".env").read_text()
        project = settings.split("COMPOSE_PROJECT_NAME=")[1].splitlines()[0]
        answers = project + "\ny\n"
        self.assertNotEqual(self.panel("purge", keys=project + "\nn\n").returncode, 0)
        self.env["VOLUME_OWNER"] = "another-project"
        self.assertNotEqual(self.panel("purge", keys=answers).returncode, 0)
        self.assertNotIn("compose stop", self.log.read_text())
        del self.env["VOLUME_OWNER"]
        (self.root / "keys/model.key").unlink()
        result = self.panel("purge", keys=answers)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("密钥备份不完整", result.stderr)
        self.assertNotIn("compose down", self.log.read_text())
        self.assertNotIn("volume rm", self.log.read_text())

    def test_upgrade(self):
        """再次查询最新发布，验证停机顺序、备份、私有文件和项目名。"""
        self.prepare_panel()
        config = self.target / ".env"
        with config.open("a") as settings:
            settings.write("PILAS_PORT=14001\nPILAS_ORIGIN=https://example.org\n")
        initial = self.target / "initial/config.yaml"
        initial.write_text("preserve")
        before = config.read_text()
        self.assertIn("sha-" + "a" * 40, before)
        result = self.panel("upgrade")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(config.read_text(), before.replace("a" * 40, "b" * 40))
        self.assertEqual(initial.read_text(), "preserve")
        calls = self.log.read_text()
        self.assertLess(calls.index("compose pull"), calls.index("compose stop"))
        self.assertLess(calls.index("pg_dump"), calls.index("migrate migrate"))
        self.assertLess(calls.index("migrate migrate"), calls.index("compose up"))
        (backup,) = self.target.glob("backup.*")
        self.assertEqual((backup / ".env").read_text(), before)
        self.assertEqual(backup.stat().st_mode & 0o777, 0o700)
        self.log.write_text("")
        self.assertEqual(self.panel("uprade").returncode, 0)
        self.assertNotIn("compose stop", self.log.read_text())

    def test_upgrade_guards(self):
        """版本未知、争锁、分叉、旧发布和拉取失败均不得中断原应用。"""
        self.prepare_panel()
        before = (self.target / ".env").read_bytes()
        for key, value, success in (
            ("RELEASE_SHA", "invalid", False),
            ("LOCK_STATUS", "1", False),
            ("RELATION", "diverged", False),
            ("RELATION", "behind", True),
            ("PULL_STATUS", "1", False),
        ):
            with self.subTest(key=key, value=value):
                self.env[key] = value
                result = self.panel("7")
                self.assertEqual(result.returncode == 0, success, result.stderr)
                self.env.pop(key)
                self.env["RELEASE_SHA"] = "b" * 40
                self.assertEqual((self.target / ".env").read_bytes(), before)
                self.assertNotIn("compose stop", self.log.read_text())

    def test_incomplete_backup(self):
        """缺少密钥时不迁移，自动恢复旧服务，返回失败。"""
        self.prepare_panel()
        (self.root / "keys/model.key").unlink()
        result = self.panel("upgrade")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("密钥备份不完整", result.stderr)
        self.assertNotIn("migrate migrate", self.log.read_text())
        self.assertIn("compose up", self.log.read_text())

    def test_existing_install(self):
        """已有实例仅安装面板，保留另一个实例占用的全局命令。"""
        result = self.execute("--install-only")
        self.assertEqual(result.returncode, 0, result.stderr)
        directory = Path(self.env["PILAS_BIN_DIR"])
        directory.mkdir()
        command = directory / "pi-las"
        command.write_text("preserve")
        self.root = self.target
        result = self.execute("--install-cli")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("已保留原命令", result.stderr)
        self.assertEqual(command.read_text(), "preserve")

    def test_upgrade_recovery(self):
        """迁移失败恢复原版，提交后若启动失败则保留新版供原地重试。"""
        self.prepare_panel()
        config = self.target / ".env"
        before = config.read_text()
        self.env["MIGRATE_STATUS"] = "9"
        result = self.panel("upgrade")
        self.assertEqual(result.returncode, 9, result.stderr)
        self.assertEqual(config.read_text(), before)
        self.assertIn("compose up", self.log.read_text())
        del self.env["MIGRATE_STATUS"]
        self.env["START_STATUS"] = "1"
        result = self.panel("upgrade")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("迁移已成功", result.stderr)
        self.assertIn("sha-" + "b" * 40, config.read_text())
        self.assertFalse(list(self.target.glob(".upgrade.*")))

    def test_invalid_release(self):
        """拒绝未绑定版本的标签和含有额外行的仓库名。"""
        with self.assertRaises(ValueError):
            installer("example/pi-las", "latest")
        with self.assertRaises(ValueError):
            installer("example/pi-las\nOTHER=1", VERSION)
