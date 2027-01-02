"""从单次发布读取有界的分片。令牌只进入授权头，不落盘、不跟随重定向。"""

import io
import json
import os
import re
import time
from hashlib import sha256
from http.client import HTTPException
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener
from zipfile import ZipFile

import pyarrow.parquet as pq
from filelock import FileLock

from .dataset import Dataset
from .language import read_tasks
from .windows import Windows

LIMIT = 128 << 20


class NoRedirect(HTTPRedirectHandler):
    """拒绝把训练授权转交另一个地址。"""

    def redirect_request(self, *args):
        """让上层将重定向作为错误处理。"""
        return


def digest(path):
    """分块校验缓存，避免同时持有两个视频副本。"""
    value = sha256()
    with path.open("rb") as file:
        while chunk := file.read(1 << 20):
            value.update(chunk)
    return value.hexdigest()


class Client:
    """限定单个控制台原点、发布编号和缓存容量。"""

    def __init__(self, url, plan_id, token, cache, cache_bytes):
        """明文 HTTP 仅允许回环测试服务，禁止在 URL 中附带凭证。"""
        site = urlsplit(url)
        local = site.scheme == "http" and site.hostname in (
            "localhost",
            "127.0.0.1",
            "::1",
        )
        if (
            (site.scheme != "https" and not local)
            or not site.hostname
            or site.username is not None
            or site.path not in ("", "/")
            or site.query
            or site.fragment
        ):
            raise ValueError("请使用训练机可达的 HTTPS 工作台根地址")
        if not re.fullmatch(r"train_[a-f0-9]{32}", plan_id):
            raise ValueError("发布编号无效")
        if (
            not isinstance(token, str)
            or len(token) > 2048
            or not re.fullmatch(
                r"sk-pilas-[A-Za-z0-9_-]{32}|[A-Za-z0-9_-]+(?:[.][A-Za-z0-9_-]+){2}",
                token,
            )
        ):
            raise ValueError(
                "请通过工作台 /api-keys 获取有效的 API Key 并设置 PILAS_API_KEY"
            )
        if type(cache_bytes) is not int or cache_bytes < LIMIT:
            raise ValueError("缓存至少需要 128 MiB")
        self.root = url.rstrip("/") + "/v1/training/" + plan_id + "/"
        self.token = token
        self.cache = Path(cache).expanduser().resolve() / "pilas-v1"
        self.cache.mkdir(mode=0o700, parents=True, exist_ok=True)
        self.budget = cache_bytes
        self.checked = {}

    def transfer(self, key, output, expected=""):
        """只重试读取中断和临时错误，使用强实体标识恢复已写入的前缀。"""
        for attempt in range(3):
            start = output.seek(0, 2)
            headers = {
                "Authorization": "Bearer " + self.token,
                "Accept-Encoding": "identity",
            }
            if start and expected:
                headers.update(
                    {"Range": f"bytes={start}-", "If-Range": f'"{expected}"'}
                )
            req = Request(self.root + key, headers=headers)
            try:
                with build_opener(NoRedirect()).open(req, timeout=120) as response:
                    checksum = response.headers.get("X-Content-SHA256", "")
                    if not re.fullmatch("[a-f0-9]{64}", checksum):
                        raise ValueError("缺少分片摘要，请检查工作台网关")
                    if response.status == 206:
                        if (
                            not expected
                            or expected != checksum
                            or not response.headers.get("Content-Range", "").startswith(
                                f"bytes {start}-"
                            )
                        ):
                            raise ValueError("续传范围或修订变化")
                    elif response.status == 200:
                        output.seek(0)
                        output.truncate()
                    else:
                        raise ValueError("意外的训练数据响应")
                    expected = checksum
                    while block := response.read(1 << 20):
                        if output.tell() + len(block) > LIMIT:
                            raise ValueError("单次响应超过 128 MiB")
                        output.write(block)
                    if getattr(response, "length", None):
                        raise HTTPException("接收中断")
                    return checksum
            except HTTPError as error:
                error.close()
                if error.code not in (429, 502, 503, 504):
                    raise RuntimeError(
                        f"训练读取失败 HTTP {error.code}，请检查发布、授权与来源修订"
                    ) from None
            except (URLError, HTTPException, TimeoutError, ConnectionError):
                if attempt == 2:
                    raise RuntimeError("训练读取中断，重试后仍不可用") from None
            time.sleep(0.3 * (attempt + 1))
        raise RuntimeError("训练服务繁忙，请稍后重试")

    def read(self, key):
        """发布清单和来源索引每次从当前授权读取。"""
        buf = io.BytesIO()
        checksum = self.transfer(key, buf)
        if sha256(buf.getbuffer()).hexdigest() != checksum:
            raise ValueError("训练清单校验失败")
        return buf.getvalue()

    def open_part(self, alias, part):
        """通过进程锁共享缓存。原子发布校验成功的分片，已打开的文件可读到本次使用结束。"""
        if not re.fullmatch("[a-f0-9]{64}", part) or not re.fullmatch(
            "set-[0-9]{2}", alias
        ):
            raise ValueError("非法分片编号")
        key = alias + "/" + part
        name = sha256((self.root + key).encode()).hexdigest()
        path = self.cache / name
        with FileLock(str(self.cache / ".lock"), timeout=420):
            marker = path.with_suffix(".sha256")
            if path.is_file() and marker.is_file():
                stat = path.stat()
                stamp = (stat.st_ino, stat.st_size, stat.st_mtime_ns)
                if self.checked.get(name) == stamp or digest(path) == marker.read_text(
                    encoding="ascii"
                ):
                    self.checked[name] = stamp
                    os.utime(path, ns=(time.time_ns(), stat.st_mtime_ns))
                    return path.open("rb")
                path.unlink()
                marker.unlink()
            # 写入前预留一个完整分片，异常退出最多留下一个工作文件。
            files = [
                p for p in self.cache.iterdir() if re.fullmatch("[a-f0-9]{64}", p.name)
            ]
            used = sum(p.stat().st_size for p in files)
            for old in sorted(files, key=lambda p: p.stat().st_atime_ns):
                if used + LIMIT <= self.budget:
                    break
                used -= old.stat().st_size
                old.unlink()
                old.with_suffix(".sha256").unlink(missing_ok=True)
                self.checked.pop(old.name, None)
            tmp = self.cache / ".partial"
            with tmp.open("wb") as file:
                checksum = self.transfer(key, file)
            if digest(tmp) != checksum:
                tmp.unlink()
                raise ValueError("分片 SHA-256 校验失败")
            marker.write_text(checksum, encoding="ascii")
            tmp.replace(path)
            stat = path.stat()
            self.checked[name] = (stat.st_ino, stat.st_size, stat.st_mtime_ns)
            return path.open("rb")


class RemoteRecording:
    """将服务端已解析的标准索引映射到与本地相同的帧、轨迹和指令接口。"""

    def __init__(self, client, alias, entry):
        """首次遇到物理来源时读取特征和指令表，不下载轨迹或视频。"""
        self.client = client
        self.alias = alias
        self.rows = {}
        self.labels = {}
        with client.open_part(alias, entry["info"]) as file:
            self.info = json.load(file)
        self.fps = self.info["fps"]
        self.cameras = sorted(entry["videos"])
        with client.open_part(alias, entry["tasks"]) as file:
            self.tasks = read_tasks(
                pq.ParquetFile(file).read(), self.info["total_tasks"]
            )
        self.scores = entry.get("scores", {})

    def open_score(self, name):
        """评分与轨迹共用已授权的分片缓存。"""
        return self.client.open_part(self.alias, self.scores[name])

    def add(self, entry):
        """还原物理来源内的局部时间和编号，保留工作流覆盖的标注。"""
        sample = entry["sample"]
        episode = sample["episode"]
        i = episode["episode_index"]
        if i in self.rows:
            raise ValueError("来源内示范重复")
        row = {
            "length": episode["length"],
            "dataset_from_index": entry["offset"],
            "pi_las/review_required": entry.get("review_required", False),
            "pi_las/timeline_source": entry.get("timeline_source"),
            "pi_las/annotations": json.dumps(sample.get("annotations", [])),
            "pi_las/action_segments": json.dumps(episode.get("action_segments", [])),
            "data": entry["data"],
            "videos": entry["videos"],
        }
        for camera in episode["cameras"] or []:
            prefix = "videos/" + camera["camera_key"] + "/"
            row[prefix + "from_timestamp"] = camera["from_seconds"]
            row[prefix + "to_timestamp"] = camera["to_seconds"]
        self.rows[i] = row
        self.labels[i] = dict(sample, supplements=entry.get("supplements", []))
        return i

    def shard(self, row, camera=None):
        """逻辑编号用作内存缓存键。"""
        return row["data"] if camera is None else row["videos"][camera]

    def open_shard(self, row, camera=None):
        """仅在消费轨迹或请求某个机位时获取分片。"""
        return self.client.open_part(self.alias, self.shard(row, camera))


class StreamingPlan:
    """按来源延迟加载，示范按 rank 和 worker 分配，不构建全局逐帧样本列表。"""

    def __init__(
        self,
        url,
        plan_id,
        *,
        api_key=None,
        cache="~/.cache/pi-las",
        cache_bytes=4 << 30,
    ):
        """只读取发布清单。授权可通过环境变量 PILAS_API_KEY 提供。"""
        self.client = Client(
            url,
            plan_id,
            api_key or os.environ.get("PILAS_API_KEY", ""),
            cache,
            cache_bytes,
        )
        self.manifest = json.loads(self.client.read("manifest"))
        if self.manifest["plan_id"] != plan_id or self.manifest["version"] != 2:
            raise ValueError("发布版本或编号不匹配")

    def _dataset(self, source):
        """逐个来源检查有序修订，避免一次载入所有数据集的标注与指令。"""
        alias = source["alias"]
        if not re.fullmatch("set-[0-9]{2}", alias):
            raise ValueError("来源别名无效")
        entries = json.loads(self.client.read(alias + "/index"))["episodes"]
        revisions = [e["sample"]["input_revision"] for e in entries]
        lengths = [e["sample"]["episode"]["length"] for e in entries]
        if (
            lengths != source["lengths"]
            or sha256("\n".join(revisions).encode()).hexdigest() != source["revision"]
        ):
            raise ValueError("来源已变化，请重新发布")
        if sorted(source["train"] + source["validation"] + source["excluded"]) != list(
            range(len(entries))
        ):
            raise ValueError("训练与验证划分重复或遗漏")
        recordings = {}
        members = []
        for entry in entries:
            key = entry["source"]
            if key not in recordings:
                recordings[key] = RemoteRecording(self.client, alias, entry)
            rec = recordings[key]
            members.append((key, rec, rec.add(entry)))
        return Dataset(source["dataset_id"], members)

    def episodes(self, split="train", *, rank=0, world_size=1, group=None):
        """每个进程按示范序号取不重叠的子集，跳过没有分配给本进程的来源。"""
        if split not in ("train", "validation") or not 0 <= rank < world_size:
            raise ValueError("划分或分布式进程参数无效")
        offset = 0
        for source in self.manifest["sources"]:
            positions = source[split]
            if group is not None:
                layouts = source.get("groups")
                if layouts is None:
                    positions = positions if group == 1 else []
                else:
                    positions = [i for i in positions if layouts[i] == group]
            selected = positions[(rank - offset) % world_size :: world_size]
            offset += len(positions)
            if selected:
                with self._dataset(source) as dataset:
                    for position in selected:
                        yield dataset.episode(position)

    def windows(self, split="train", *, rank=0, world_size=1, group=None, **options):
        """每次只索引一条轨迹，消耗完当前窗口再读取下一条示范。"""
        if group is None and any("groups" in s for s in self.manifest["sources"]):
            raise ValueError("存在多种数据结构，请用 group 指定要组批的分组编号")
        options.setdefault("horizon", self.manifest["horizon"])
        for episode in self.episodes(
            split, rank=rank, world_size=world_size, group=group
        ):
            yield from Windows([episode], **options)

    def window_counts(self, split="train", *, group=None, **options):
        """逐条读取轨迹计算可用和因尾部不足丢弃的窗口数，不下载视频。"""
        if group is None and any("groups" in s for s in self.manifest["sources"]):
            raise ValueError("请指定要统计的分组编号")
        options.setdefault("horizon", self.manifest["horizon"])
        available = dropped = 0
        for episode in self.episodes(split, group=group):
            windows = Windows([episode], **options)
            available += len(windows)
            dropped += windows.dropped
        return {"available": available, "dropped": dropped}

    def export_lerobot(self, directory):
        """仅导出本次发布选集，在全新目录生成独立训练根和可选验证根。"""
        from .export import export_lerobot

        return export_lerobot(self, directory)

    def examples(self, directory):
        """按明确请求保存受限的参考文件，不执行下载的脚本，不覆盖既有目录。"""
        output = Path(directory)
        allowed = {
            "plan.json",
            "README.md",
            "check_data.py",
            "pytorch.py",
            "lingbot.py",
            "pi07.py",
        }
        with ZipFile(io.BytesIO(self.client.read("kit"))) as archive:
            if any(
                f.filename not in allowed or f.file_size > 32 << 20
                for f in archive.infolist()
            ):
                raise ValueError("示例包内容异常")
            output.mkdir(parents=True)
            for name in archive.namelist():
                (output / name).write_bytes(archive.read(name))
