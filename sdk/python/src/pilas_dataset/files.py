"""核对本地交付边界、来源顺序和 LeRobot V3 文件索引。"""

import json
import re
from hashlib import sha256
from pathlib import Path

import pyarrow.parquet as pq

from .language import read_tasks


def _file(root, name):
    """仅解析根下的相对文件，不允许越界或不受信的路径模板。"""
    if (
        not isinstance(name, str)
        or "\\" in name
        or any(part in ("", ".", "..") for part in name.split("/"))
    ):
        raise ValueError("非法相对路径")
    path = (root / name).resolve()
    if not path.is_relative_to(root) or not path.is_file():
        raise ValueError("数据文件不在目录内或已缺失")
    return path


def verify(root):
    """按清单流式校验每个文件，不把大视频整体载入内存。"""
    manifest = json.loads(_file(root, "_SUCCESS.json").read_bytes())
    paths = set()
    for item in manifest["files"]:
        name = item["path"]
        file = _file(root, name)
        if name in paths or file.stat().st_size != item["size"]:
            raise ValueError("清单重复或文件大小不匹配")
        paths.add(name)
        digest = sha256()
        with file.open("rb") as stream:
            while block := stream.read(1 << 20):
                digest.update(block)
        if digest.hexdigest() != item["sha256"]:
            raise ValueError("交付文件 SHA-256 校验失败")
    return manifest, paths


class Recording:
    """一份物理 V3 目录，任务编号与分片偏移仅在此来源内解释。"""

    def __init__(self, root, prefix="", allowed=None):
        """加载特征与示范索引。交付模式只读经过摘要检查的文件。"""
        self.root = Path(root).resolve()
        self.prefix = prefix
        self.allowed = allowed
        self.info = json.loads(self.path("meta/info.json").read_bytes())
        self.fps = self.info["fps"]
        if self.info["codebase_version"] != "v3.0" or not 0 < self.fps <= 1000:
            raise ValueError("需要有效的 LeRobot V3 帧率和版本")
        features = self.info["features"]
        self.cameras = sorted(k for k, v in features.items() if v["dtype"] == "video")
        if any("/" in k or k in ("", ".", "..") for k in self.cameras):
            raise ValueError("机位名称无效")
        self.tasks = read_tasks(
            pq.read_table(self.path("meta/tasks.parquet")), self.info["total_tasks"]
        )
        self.scores = {
            file.stem: self.path("scores/" + file.name)
            for file in (self.root / "scores").glob("*.parquet")
            if re.fullmatch(r"[a-zA-Z0-9_.-]+[.]parquet", file.name)
        }
        self.rows = []
        if allowed is not None:
            names = [key[len(prefix) :] for key in allowed if key.startswith(prefix)]
        else:
            directory = (self.root / "meta/episodes").resolve()
            if not directory.is_relative_to(self.root):
                raise ValueError("示范目录越界")
            names = [
                file.relative_to(self.root).as_posix()
                for chunk in directory.glob("chunk-*")
                if not chunk.is_symlink()
                for file in chunk.glob("file-*.parquet")
            ]
        for name in sorted(names):
            if not re.fullmatch(
                r"meta/episodes/chunk-[0-9]+/file-[0-9]+[.]parquet", name
            ):
                continue
            table = pq.read_table(self.path(name))
            self.rows.extend(table.to_pylist())
        self.rows.sort(key=lambda row: row["episode_index"])
        offset = 0
        for index, row in enumerate(self.rows):
            end = offset + row["length"]
            if (
                row["episode_index"] != index
                or row["length"] <= 0
                or (row["dataset_from_index"], row["dataset_to_index"]) != (offset, end)
            ):
                raise ValueError("示范编号或全局帧范围不连续")
            offset = end
            self.shard(row)
            for camera in self.cameras:
                self.shard(row, camera)
        if (
            not self.rows
            or len(self.rows) != self.info["total_episodes"]
            or offset != self.info["total_frames"]
        ):
            raise ValueError("示范总数或总帧数不匹配")
        self.labels = {}
        if allowed is not None:
            with self.path("meta/annotations.jsonl").open(encoding="utf-8") as stream:
                for line in stream:
                    sample = json.loads(line)
                    key = sample["episode"]["episode_index"]
                    if key in self.labels:
                        raise ValueError("标注重复")
                    self.labels[key] = sample
            if set(self.labels) != set(range(len(self.rows))):
                raise ValueError("标注未覆盖交付清单")

    def path(self, name):
        """拒绝未列入完成清单的分片。"""
        key = self.prefix + name
        if self.allowed is not None and key not in self.allowed:
            raise ValueError("索引引用未核验文件")
        return _file(self.root, key)

    def open_score(self, name):
        """按已核验的评分文件名打开评分表。"""
        return self.scores[name].open("rb")

    def open_shard(self, row, camera=None):
        """在当前调用作用域打开已核对路径的分片。"""
        return self.shard(row, camera).open("rb")

    def shard(self, row, camera=None):
        """固定使用 PI-LAS 支持的 V3 分片规则，不执行用户模板。"""
        base = "data" if camera is None else f"videos/{camera}"
        chunk = row[base + "/chunk_index"]
        number = row[base + "/file_index"]
        extension = "parquet" if camera is None else "mp4"
        if min(chunk, number) < 0:
            raise ValueError("分片索引无效")
        return self.path(f"{base}/chunk-{chunk:03d}/file-{number:03d}.{extension}")


def read_export(root):
    """按工作流输出顺序复原来源，拒绝重复、遗漏和未知原始编号。"""
    root = Path(root).resolve()
    manifest, paths = verify(root)
    sources = manifest.get("sources", {"": ""})
    if not sources or len(set(sources.values())) != len(sources):
        raise ValueError("来源映射重复或为空")
    expected = {prefix + "meta/info.json" for prefix in sources.values()}
    actual = {
        name
        for name in paths
        if name == "meta/info.json" or name.endswith("/meta/info.json")
    }
    if expected != actual:
        raise ValueError("来源目录和文件清单不一致")
    recordings = {}
    for key, prefix in sources.items():
        if prefix and (
            not prefix.endswith("/") or "/" in prefix[:-1] or prefix[:-1] in (".", "..")
        ):
            raise ValueError("来源目录无效")
        recordings[key] = Recording(root, prefix, paths)
    members = [
        (key, i) for key, rec in recordings.items() for i in range(len(rec.rows))
    ]
    order = members
    if "sources" in manifest:
        order = [(o["source_key"], o["episode"]) for o in manifest["origins"]]
    if (
        len(order) != manifest["episodes"]
        or len(order) != len(members)
        or set(order) != set(members)
    ):
        raise ValueError("多来源示范映射不一致")
    return manifest["dataset_id"], [
        (key, recordings[key], index) for key, index in order
    ]
