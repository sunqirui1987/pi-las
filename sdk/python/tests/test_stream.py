"""验证断点恢复、缓存预算、摘要失败和大规模数据的惰性分配。"""

import json
from hashlib import sha256
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread

import pytest
from pilas_dataset.remote import LIMIT, Client, StreamingPlan

PLAN = "train_" + "a" * 32
TOKEN = "sk-pilas-" + "a" * 32


def test_existing_jwt(tmp_path):
    """已签发的程序 JWT 仍可用于取数。"""
    Client("https://example.invalid", PLAN, "header.payload.signature", tmp_path, LIMIT)


def test_reject_legacy_key(tmp_path):
    """旧凭证无法用于新版远程取数。"""
    with pytest.raises(ValueError, match="API Key"):
        Client(
            "https://example.invalid", PLAN, "pi_client_" + "b" * 64, tmp_path, LIMIT
        )


def test_resume(tmp_path):
    """回环服务首次截断响应，第二次必须带 Range 和 If-Range 并恢复正确内容。"""
    content = b"test" * 4096
    seen = []
    checksum = sha256(content).hexdigest()

    class Partial(BaseHTTPRequestHandler):
        """只返回测试用固定字节，记录续传偏移。"""

        def do_GET(self):
            """主动断开第一次连接以模拟传输中断。"""
            assert self.headers["Authorization"] == "Bearer " + TOKEN
            seen.append((self.headers.get("Range"), self.headers.get("If-Range")))
            start = 0 if len(seen) == 1 else 512
            self.send_response(200 if start == 0 else 206)
            self.send_header("X-Content-SHA256", checksum)
            self.send_header("Content-Length", str(len(content) - start))
            if start:
                self.send_header(
                    "Content-Range", f"bytes 512-{len(content) - 1}/{len(content)}"
                )
            self.end_headers()
            self.wfile.write(content[512:] if start else content[:512])
            self.close_connection = True

    with ThreadingHTTPServer(("127.0.0.1", 0), Partial) as server:
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            client = Client(
                f"http://127.0.0.1:{server.server_port}", PLAN, TOKEN, tmp_path, LIMIT
            )
            with client.open_part("set-01", "a" * 64) as part:
                assert part.read() == content
            with client.open_part("set-01", "a" * 64) as cached:
                assert cached.read() == content
            assert seen == [(None, None), ("bytes=512-", f'"{checksum}"')]
        finally:
            server.shutdown()
            thread.join()


def test_cache(tmp_path, monkeypatch):
    """缩小预算到一个分片，检查淘汰与错误文件不入缓存。"""
    client = Client("https://example.invalid", PLAN, TOKEN, tmp_path, LIMIT)
    calls = []

    def transfer(key, output):
        """第三次读取模拟损坏响应。"""
        calls.append(key)
        output.write(key.encode())
        return sha256(key.encode()).hexdigest() if len(calls) < 3 else "0" * 64

    monkeypatch.setattr(client, "transfer", transfer)
    for name in ["a", "b"]:
        with client.open_part("set-01", name * 64) as part:
            assert part.read().endswith(name.encode() * 64)
    with pytest.raises(ValueError, match="SHA-256"):
        client.open_part("set-01", "a" * 64)
    assert len(calls) == 3
    with pytest.raises(ValueError):
        Client("http://private.invalid", PLAN, TOKEN, tmp_path, LIMIT)


def test_large_manifest(tmp_path, monkeypatch):
    """用 10 TiB 逻辑清单验证首样本只触及第一份来源，分布式分配无重复。"""
    sources = [
        {"alias": f"set-{i:02d}", "bytes": 1 << 40, "train": [0, 1], "validation": [2]}
        for i in range(1, 11)
    ]

    def manifest(self, key):
        """只返回清单，任何额外请求均为测试失败。"""
        assert key == "manifest"
        return json.dumps({"plan_id": PLAN, "version": 2, "sources": sources}).encode()

    monkeypatch.setattr(Client, "read", manifest)
    stream = StreamingPlan(
        "https://example.invalid", PLAN, api_key=TOKEN, cache=tmp_path
    )
    opened = []

    class FakeDataset:
        """记录实际访问的来源，避免分配 TB 级空间。"""

        def __init__(self, source):
            """把别名作为测试数据集编号。"""
            self.alias = source["alias"]

        def __enter__(self):
            """记录本次只读访问。"""
            opened.append(self.alias)
            return self

        def __exit__(self, *args):
            """让调用方捕获全部异常。"""
            return False

        def episode(self, i):
            """使用唯一二元组标识示范。"""
            return self.alias, i

    monkeypatch.setattr(stream, "_dataset", FakeDataset)
    assert next(stream.episodes()) == ("set-01", 0)
    assert opened == ["set-01"]
    ranks = [set(stream.episodes(rank=i, world_size=3)) for i in range(3)]
    assert sum(map(len, ranks)) == len(set.union(*ranks)) == 20
    assert not set.union(*ranks).intersection(stream.episodes("validation"))
