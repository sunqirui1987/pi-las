"""离线核对配置导入、部署寻址和固定实录清单。只使用合成凭证和临时文件。"""

import hashlib
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from gateway import Failure, Gateway, instance_url
from samples import verify_files
from settings import platform_settings, read_values, synchronize
from environment import prepare
import yaml


class SettingsTest(unittest.TestCase):
    """覆盖重复运行、冲突保护、停用授权、脱敏和登录权限。"""

    def setUp(self):
        """每个测试使用独立的配置文件。"""
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name) / ".env"

    def test_sync(self):
        """凭证仅经标准输入交付，源码和安装版使用一致的字段。"""
        self.path.write_text(
            "PILAS_PORT=13000\n"
            "MODEL_BASE_URL=https://model.example.org/\n"
            "MODEL_API_KEY='dummy#key' # 本地测试\n"
            "MODEL_DEFAULT_MODEL=model\n"
            "LAS_DEFAULT_API_KEY=dummy\n"
            "QINIU_RECORDING_BUCKET=recordings\n"
            "QINIU_RECORDING_PREFIX=videos\n"
            "QINIU_RECORDING_S3_ENDPOINT=https://s3.example.org\n"
            "QINIU_RECORDING_ACCESS_KEY=dummy\n"
            "QINIU_RECORDING_SECRET_KEY=dummy\n"
            "QINIU_RECORDING_DOWNLOAD_DOMAIN=play.example.org/\n"
        )
        settings = platform_settings(read_values(self.path))
        body = settings["QINIU_RECORDING"]
        self.assertEqual(body["prefix"], "videos/")
        self.assertEqual(body["download_domain"], "https://play.example.org")
        self.assertEqual(settings["MODEL"]["api_key"], "dummy#key")
        values = {"ADMIN_EMAIL": "test@example.org", "ADMIN_PASSWORD": "dummy"}
        for installed in (True, False):
            with patch("settings.subprocess.run") as run:
                synchronize(values, settings, installed)
            args, kwargs = run.call_args
            self.assertNotIn("dummy", str(args))
            self.assertEqual(args[0][0], "docker" if installed else "go")
            self.assertEqual(json.loads(kwargs["input"])["password"], "dummy")
            self.assertNotIn("env", kwargs)

    def test_local_configuration(self):
        """校验地址、口令解码、文件权限和重复执行保留其他配置。"""
        directory = self.path.parent
        config = directory / "config.yaml"
        pg = directory / "postgres.yaml"
        config.write_text("ros2:\n  runtime: docker\n")
        pg.write_text("services:\n  postgres:\n    environment: {}\n")
        self.path.write_text(
            "DATABASE_URL=postgres://test:a%23b@127.0.0.1:54110/demo\n"
            "LISTEN_ADDRESS=127.0.0.1:19000\n"
            "CONSOLE_ORIGIN=http://127.0.0.1:3100\n"
            "ADMIN_EMAIL=test@example.org\nADMIN_NAME=测试管理员\nADMIN_PASSWORD=dummy\n"
            "LAS_DEFAULT_API_KEY=private-token\n"
        )
        values = read_values(self.path)
        for _ in range(2):
            prepare(values, directory)
        data = yaml.safe_load(config.read_text())
        self.assertEqual(data["ros2"]["runtime"], "docker")
        self.assertEqual(data["admin"]["password"], "dummy")
        self.assertNotIn("private-token", config.read_text())
        service = yaml.safe_load(pg.read_text())["services"]["postgres"]
        self.assertEqual(service["environment"]["POSTGRES_PASSWORD"], "a#b")
        self.assertEqual(service["environment"]["POSTGRES_DB"], "demo")
        for path in (config, pg):
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        previous = config.read_bytes()
        with self.assertRaises(Failure):
            prepare(dict(values, LISTEN_ADDRESS="0.0.0.0:8080"), directory)
        self.assertEqual(config.read_bytes(), previous)

    def test_malformed(self):
        """拒绝半组凭证、重复值、引用表达式和链接，错误不回显配置。"""
        for raw in (
            "ADMIN_PASSWORD=dummy",
            "MODEL_API_KEY=dummy",
            "LAS_DEFAULT_API_KEY=dummy\nLAS_DEFAULT_API_KEY=other",
            "LAS_DEFAULT_API_KEY=$(dummy)",
            "LAS_DEFAULT_API_KEY='dummy",
        ):
            self.path.write_text(raw)
            with self.assertRaises(Failure) as error:
                platform_settings(read_values(self.path))
            self.assertNotIn("dummy", str(error.exception))
        link = self.path.with_name("link")
        link.symlink_to(self.path)
        with self.assertRaises(Failure):
            read_values(link)

    def test_member_denied(self):
        """普通成员不能触发保存，被拒绝后退出当前会话。"""
        api = Gateway()
        with (
            patch.object(api, "call", side_effect=[{"role": "member"}, None]) as call,
            patch("builtins.input", return_value="test@example.org"),
            patch("getpass.getpass", return_value="dummy"),
            self.assertRaises(Failure),
            api.login(),
        ):
            self.fail("普通成员进入管理员流程")
        call.assert_called_with("/internal/auth/logout", {})

    def test_compose_address(self):
        """部署命令只允许访问当前实例的回环端口。"""
        with patch(
            "gateway.subprocess.check_output", return_value="127.0.0.1:13001\n"
        ) as port:
            self.assertEqual(instance_url(), "http://127.0.0.1:13001")
            for address in ("0.0.0.0:3000", "example.org:443", "127.0.0.1:0"):
                port.return_value = address
                with self.assertRaises(Failure):
                    instance_url()

    def test_pinned_files(self):
        """旧目录重新核验，禁止未登记文件、软链、缺失文件和内容替换。"""
        root = Path(self.temp.name)
        path = root / "demo"
        path.write_bytes(b"complete")
        manifest = root / "SHA256SUMS"
        manifest.write_text(hashlib.sha256(path.read_bytes()).hexdigest() + "  demo\n")
        with patch(
            "samples.MANIFEST_SHA256", hashlib.sha256(manifest.read_bytes()).hexdigest()
        ):
            verify_files(root)
            self.path.touch()
            with self.assertRaises(Failure):
                verify_files(root)
            self.path.unlink()
            path.write_bytes(b"bad")
            with self.assertRaises(Failure):
                verify_files(root)
            path.unlink()
            with self.assertRaises(Failure):
                verify_files(root)
            path.symlink_to(manifest)
            with self.assertRaises(Failure):
                verify_files(root)
