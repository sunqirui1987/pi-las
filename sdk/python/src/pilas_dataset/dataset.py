"""按原始示范读取有界轨迹分片及对齐的 RGB 图像，避免跨机位混用时间原点。"""

import json
import os
from dataclasses import dataclass

import numpy as np
import pyarrow.parquet as pq

from .files import Recording, read_export


@dataclass(frozen=True)
class Frame:
    """单帧训练输入和监督。缺失的状态、动作或动作段为 None。"""

    timestamp: float
    images: dict
    instruction: str
    state: np.ndarray | None
    action: np.ndarray | None
    segment: dict | None


def _image(recording, row, camera, seconds):
    """按机位分片的显示时间回溯关键帧，在半帧内选取真实 RGB 帧。"""
    import av

    prefix = f"videos/{camera}/"
    start = row[prefix + "from_timestamp"]
    end = row[prefix + "to_timestamp"]
    target = start + seconds
    if not 0 <= start <= target < end:
        raise ValueError("视频时间越界")
    with recording.open_shard(row, camera) as file, av.open(file) as container:
        video = container.streams.video[0]
        video.thread_count = 1
        container.seek(int(target / video.time_base), stream=video)
        tolerance = 0.5 / recording.fps
        for frame in container.decode(video):
            if frame.time is None:
                continue
            if frame.time > target + tolerance:
                break
            if (
                start - 1e-6 <= frame.time < end
                and abs(frame.time - target) <= tolerance
            ):
                return frame.to_ndarray(format="rgb24")
    raise ValueError("无法解码指定时间的相机帧")


def _vector(table, name, features):
    """单轴标量与多轴列表统一为有限的二维浮点矩阵。"""
    if name not in features:
        return None
    (size,) = features[name]["shape"]
    data = np.asarray(table[name].to_pylist(), dtype=np.float32)
    if size == 1 and data.ndim == 1:
        data = data[:, None]
    if size < 1 or data.shape != (len(table), size) or not np.isfinite(data).all():
        raise ValueError(f"{name} 维度或数值无效")
    return data


class Episode:
    """一条示范，保留输出序号、来源编号、原始索引和工作流标注。"""

    def __init__(self, dataset, position, source, recording, index):
        """动作段使用当前示范相对秒数，空白时段不补标注。"""
        self.dataset = dataset
        self.position = position
        self.source = source
        self.recording = recording
        self.index = index
        self.row = recording.rows[index]
        self.length = self.row["length"]
        self.label = recording.labels.get(index, {})
        self.annotations = json.loads(self.row.get("pi_las/annotations") or "[]")
        self.segments = json.loads(self.row.get("pi_las/action_segments") or "[]")
        previous = 0
        for segment in self.segments:
            if (
                not previous
                <= segment["start"]
                < segment["end"]
                <= self.length / recording.fps
            ):
                raise ValueError("动作段超界或交叠")
            previous = segment["end"]

    def trajectory(self):
        """核对局部帧号、全局帧号、指令索引和时间，返回当前示范的数值列。"""
        return self.dataset._trajectory(self)

    def frame(self, t, cameras=None):
        """t 为示范内零基帧号，空机位列表只读数值与语言。"""
        if not 0 <= t < self.length:
            raise IndexError("帧号超出当前示范")
        states, actions, tasks = self.trajectory()
        seconds = t / self.recording.fps
        images = {}
        for key in self.recording.cameras if cameras is None else cameras:
            name = key if key in self.recording.cameras else "observation.images." + key
            if name not in self.recording.cameras:
                raise ValueError("不存在指定机位")
            images[key] = _image(self.recording, self.row, name, seconds)
        segment = next(
            (s for s in self.segments if s["start"] <= seconds < s["end"]), None
        )
        return Frame(
            seconds,
            images,
            self.recording.tasks[tasks[t]],
            None if states is None else states[t],
            None if actions is None else actions[t],
            segment,
        )


class Dataset:
    """本地数据集，只缓存最近的轨迹分片及当前示范，视频按需解码。"""

    @classmethod
    def open_export(cls, root):
        """校验 PI-LAS 单来源或多来源交付，缺少完成清单即拒绝。"""
        return cls(*read_export(root))

    @classmethod
    def open_lerobot(cls, root):
        """显式打开原生 V3 根，不冒充经 PI-LAS 核验的交付。"""
        recording = Recording(root)
        return cls(None, [("", recording, i) for i in range(len(recording.rows))])

    def __init__(self, dataset_id, members):
        """按输出序号组织示范，不将来源内编号用作全局主键。"""
        self.dataset_id = dataset_id
        self.episodes = [Episode(self, i, *member) for i, member in enumerate(members)]
        self._cache = {}

    def __enter__(self):
        """进入本地读取作用域。"""
        return self

    def __exit__(self, *args):
        """释放轨迹缓存，不吞掉校验异常。"""
        self._cache.clear()

    def __getstate__(self):
        """多进程加载时不把父进程的轨迹缓存序列化给每个工作进程。"""
        return dict(self.__dict__, _cache={})

    def __len__(self):
        """返回示范总数。"""
        return len(self.episodes)

    def episode(self, i):
        """按输出编号取回示范。"""
        if not 0 <= i < len(self):
            raise IndexError("示范编号越界")
        return self.episodes[i]

    def describe(self):
        """返回每个来源的语义与机位声明，供人工核对控制方式。"""
        return {e.source: e.recording.info for e in self.episodes}

    def windows(self, *, episodes=None, **options):
        """生成指定示范的连续动作样本，参数含义见 Windows。"""
        from .windows import Windows

        selected = range(len(self)) if episodes is None else episodes
        return Windows([self.episode(i) for i in selected], **options)

    def _trajectory(self, episode):
        """轨迹分片可容纳多条示范，过滤后按帧范围验证完整性。"""
        rec = episode.recording
        cache = self._cache
        if cache.get("pid") != os.getpid():
            cache.clear()
            cache["pid"] = os.getpid()
        if cache.get("episode") == episode.position:
            return cache["values"]
        path = rec.shard(episode.row)
        features = rec.info["features"]
        if path != cache.get("path"):
            columns = [
                "index",
                "episode_index",
                "frame_index",
                "timestamp",
                "task_index",
            ]
            columns.extend(k for k in ("observation.state", "action") if k in features)
            with rec.open_shard(episode.row) as file:
                cache["table"] = pq.ParquetFile(file).read(columns=columns)
            cache["path"] = path
        table = cache["table"]
        table = table.filter(table["episode_index"].to_numpy() == episode.index)
        offsets = np.arange(episode.length)
        if not np.array_equal(
            table["frame_index"].to_numpy(), offsets
        ) or not np.array_equal(
            table["index"].to_numpy(), offsets + episode.row["dataset_from_index"]
        ):
            raise ValueError("帧索引与示范不匹配")
        stamps = table["timestamp"].to_numpy()
        if (
            not np.isfinite(stamps).all()
            or np.any(np.diff(stamps) <= 0)
            or np.any(np.abs(stamps - offsets / rec.fps) > 0.5 / rec.fps)
        ):
            raise ValueError("轨迹时间不连续")
        tasks = table["task_index"].to_numpy()
        if not set(tasks).issubset(rec.tasks):
            raise ValueError("轨迹引用未知任务")
        values = (
            _vector(table, "observation.state", features),
            _vector(table, "action", features),
            tasks,
        )
        for array in values:
            if array is not None:
                array.setflags(write=False)
        cache.update(episode=episode.position, values=values)
        return values
