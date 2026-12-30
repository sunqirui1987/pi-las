"""在临时缓存中验证构建包的镜像切换和完整性检查，不访问外部网络。"""

import hashlib
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from deploy.build import toolchains

MIRRORS = ("https://mirrors.aliyun.com/golang", "https://mirrors.nju.edu.cn/golang")
ARCHIVE = b"verified archive"
DIGEST = hashlib.sha256(ARCHIVE).hexdigest()


class DownloadTest(unittest.TestCase):
    """验证中断、缓存命中和被篡改的包都遵守同一摘要约束。"""

    def setUp(self):
        """将下载限制在单个测试的私有目录。"""
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.cache = Path(directory.name)
        cache = patch.object(toolchains, "CACHE", self.cache)
        cache.start()
        self.addCleanup(cache.stop)

    def test_network_failure(self):
        """模拟 curl 35，接着从备用源成功下载，重试时只读已校验的缓存。"""
        urls = []

        def transfer(command, **kwargs):
            """首个源留下残片，备用源应从空文件开始。"""
            output = command[command.index("-o") + 1]
            self.assertFalse(output.exists())
            urls.append(command[-1])
            if len(urls) == 1:
                output.write_bytes(b"partial")
                return subprocess.CompletedProcess(command, 35)
            output.write_bytes(ARCHIVE)
            return subprocess.CompletedProcess(command, 0)

        with patch.object(subprocess, "run", side_effect=transfer):
            for _ in range(2):
                path = toolchains.fetch("go.tar.gz", MIRRORS, "go.tar.gz", DIGEST)
                self.assertEqual(path.read_bytes(), ARCHIVE)
        self.assertEqual(urls, [f"{mirror}/go.tar.gz" for mirror in MIRRORS])

    def test_invalid_download_or_cache(self):
        """摘要错误时立即停止，不切换来源或留下损坏的文件。"""

        def corrupt(command, **kwargs):
            """模拟成功返回了错误内容的镜像。"""
            command[command.index("-o") + 1].write_bytes(b"corrupt")
            return subprocess.CompletedProcess(command, 0)

        with patch.object(subprocess, "run", side_effect=corrupt) as run:
            for cached in (False, True):
                if cached:
                    (self.cache / "go.tar.gz").write_bytes(b"corrupt")
                with self.assertRaisesRegex(SystemExit, "完整性校验失败"):
                    toolchains.fetch("go.tar.gz", MIRRORS, "go.tar.gz", DIGEST)
                self.assertEqual(list(self.cache.iterdir()), [])
            run.assert_called_once()

    def test_mirrors_unavailable(self):
        """所有来源都失败时只访问声明的镜像并报告失败。"""
        failure = subprocess.CompletedProcess([], 28)
        with patch.object(subprocess, "run", return_value=failure) as run:
            with self.assertRaisesRegex(SystemExit, "国内镜像均不可用"):
                toolchains.fetch("go.tar.gz", MIRRORS, "go.tar.gz", DIGEST)
            self.assertEqual(run.call_count, len(MIRRORS))
        self.assertEqual(list(self.cache.iterdir()), [])
