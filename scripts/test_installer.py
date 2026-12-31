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

    def test_pinned_checkout(self):
        """默认安装脚本自带全部公开部署文件，禁用下载仍可生成配置。"""
        wget = self.root / "wget"
        wget.write_text("#!/bin/sh\nexit 1\n")
        wget.chmod(0o700)
        self.env["PATH"] = f"{self.root}:{os.environ['PATH']}"
        script = (SOURCE.parents[1] / "install.sh").read_text()
        result = self.execute("--install-only", script=script)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertRegex(
            (self.target / ".env").read_text(), r"PILAS_TAG=sha-[a-f0-9]{40}\n"
        )
        self.assertTrue((self.target / "docker-compose.yml").is_file())
        self.assertTrue((self.target / "initial/config.example.yaml").is_file())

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
        """使用 Docker 命令替身核对先拉取后等待健康，下载失败不得启动或丢失文件。"""
        docker = self.root / "docker"
        docker.write_text(
            """#!/bin/sh
set -eu
echo "$*" >> "$DOCKER_LOG"
case "$1 $2" in
    'compose version')
        echo "${TEST_COMPOSE_VERSION:-2.30.3-desktop.1}"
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
        self.env.update(
            PATH=f"{docker.parent}:{os.environ['PATH']}",
            DOCKER_LOG=str(self.root / "version-check"),
            TEST_COMPOSE_VERSION="2.29.0",
        )
        self.assertNotEqual(self.execute().returncode, 0)
        self.assertFalse(self.target.exists())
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

    def test_invalid_release(self):
        """拒绝未绑定版本的标签和含有额外行的仓库名。"""
        with self.assertRaises(ValueError):
            installer("example/pi-las", "latest")
        with self.assertRaises(ValueError):
            installer("example/pi-las\nOTHER=1", VERSION)
