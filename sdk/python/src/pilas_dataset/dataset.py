"""按原始示范读取有界轨迹分片及对齐的 RGB 图像，避免跨机位混用时间原点。"""

import json
import os
from dataclasses import dataclass

import numpy as np
import pyarrow.parquet as pq

from .files import Recording, read_export
from .language import persistent_rows, source_segments, subtask_recipe, subtask_starts
from .depth import decode_depth, depth_info


@dataclass(frozen=True)
class Frame:
    """单帧训练输入和监督。缺失的状态、动作或动作段为 None。"""

    timestamp: float
    images: dict
    instruction: str
    state: np.ndarray | None
    action: np.ndarray | None
    segment: dict | None
    source_times_ns: dict[str, int] | None = None
    subtask: str = ""
    language_events: tuple = ()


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
        video.codec_context.thread_count = 1
        # 含 B 帧的视频按解码时间定位，提前回溯后用展示时间精确选帧。
        seek = max(0.0, target - (video.codec_context.has_b_frames + 2) / recording.fps)
        container.seek(int(seek / video.time_base), stream=video)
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
                info = depth_info(recording.info["features"][camera])
                if info is not None:
                    return decode_depth(frame, info)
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
        self.review_required = bool(self.row.get("pi_las/review_required"))
        self.timeline_source = self.row.get("pi_las/timeline_source") or None
        if "pi_las/supplements" in self.row:
            supplements = json.loads(self.row["pi_las/supplements"] or "[]")
            if not isinstance(supplements, list):
                raise ValueError("示范补充标注格式无效")
            self.label = dict(self.label, supplements=supplements)
        self.annotations = json.loads(self.row.get("pi_las/annotations") or "[]")
        self._segments = json.loads(self.row.get("pi_las/action_segments") or "[]")
        if "pi_las/action_segments" not in self.row:
            self._segments = None
        previous = 0
        for segment in self._segments or []:
            subtask = segment.get("subtask", "")
            if (
                not isinstance(subtask, str)
                or len(subtask.encode()) > 1024
                or "\x00" in subtask
            ):
                raise ValueError("子任务指令无效")
            if (
                not previous
                <= segment["start"]
                < segment["end"]
                <= self.length / recording.fps
            ):
                raise ValueError("动作段超界或交叠")
            previous = segment["end"]

    @property
    def persistent(self):
        """按需读取当前示范的持续语言，同一帧表复用数值列缓存。"""
        if "language_persistent" not in self.recording.info["features"]:
            return []
        self.trajectory()
        return self.dataset._cache["persistent"]

    @property
    def segments(self):
        """明确清空的主轨不从源帧复原。"""
        if self._segments is None:
            items = self.persistent
            self._segments = (
                source_segments(
                    items,
                    self.dataset._cache["current"]["timestamp"].to_numpy(),
                    self.recording.fps,
                )
                if items
                else []
            )
        return self._segments

    @segments.setter
    def segments(self, value):
        """本地校对只替换当前示范的动作段。"""
        self._segments = value

    def operator_outputs(self, operator_id, *, include_supplements=False):
        """按算子编号读取本条示范的工作流结果，合并版本的其他标注需显式加入。"""
        if not isinstance(operator_id, str) or not operator_id.strip():
            raise ValueError("请指定算子编号")
        annotations = list(self.annotations)
        if include_supplements:
            for extra in self.label.get("supplements", []):
                annotations.extend(extra["sample"].get("annotations", []))
        results = []
        for entry in annotations:
            if entry.get("operator_id") != operator_id:
                continue
            text = entry["text"]
            if entry.get("value_type") in ("object", "array") or entry.get("kind") in (
                "actions",
                "sop",
                "objects",
            ):
                results.append(json.loads(text))
            else:
                results.append(text)
        return results

    def interactions(self, t, *, include_supplements=False):
        """只取当前帧已标注的交互物品，返回实例编号、类别和交互区间供筛选或辅助监督。"""
        if not 0 <= t < self.length:
            raise IndexError("帧号超出当前示范")
        seconds = t / self.recording.fps
        for result in self.operator_outputs(
            "embodied_object_recognition", include_supplements=include_supplements
        ):
            categories = result if isinstance(result, list) else result["objects"]
            for category in categories:
                for instance in category["instances"]:
                    for span in instance["interactions"]:
                        if span["start"] <= seconds < span["end"]:
                            yield {
                                "category": category["category"],
                                "id": instance["id"],
                                "name": instance["name"],
                                "interaction": span,
                            }

    def trajectory(self):
        """核对局部帧号、全局帧号、指令索引和时间，返回当前示范的数值列。"""
        return self.dataset._trajectory(self)

    def render_subtask(self, t):
        """用 LeRobot 联合训练配方渲染一帧。首条指令前没有文本目标。"""
        from lerobot.datasets.language_render import render_sample

        frame = self.frame(t, cameras=[])
        if not frame.subtask:
            return None
        stamps = self.dataset._cache["current"]["timestamp"].to_numpy()
        return render_sample(
            recipe=subtask_recipe(),
            persistent=persistent_rows(self, stamps),
            events=frame.language_events,
            t=frame.timestamp,
            sample_idx=self.row["dataset_from_index"] + t,
            task=frame.instruction,
        )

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
        current = ""
        for start, text in subtask_starts(self):
            if start > t:
                break
            current = text
        table = self.dataset._cache["current"]
        events = (
            table["language_events"][t].as_py()
            if "language_events" in table.column_names
            else []
        )
        return Frame(
            float(table["timestamp"][t].as_py()),
            images,
            self.recording.tasks[tasks[t]],
            None if states is None else states[t],
            None if actions is None else actions[t],
            segment,
            {
                name: int(values[t])
                for name, values in self.dataset._cache["times"].items()
            }
            or None,
            current,
            tuple(events or []),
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
        time_columns = [key for key in features if key.startswith("pi_las.time_ns.")]
        if path != cache.get("path"):
            columns = [
                "index",
                "episode_index",
                "frame_index",
                "timestamp",
                "task_index",
            ]
            columns.extend(time_columns)
            columns.extend(
                k
                for k, feature in features.items()
                if feature["dtype"] != "video"
                and k not in columns
                and k not in ("observation.state", "action")
            )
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
        cache["current"] = table
        if "language_persistent" in features:
            column = table["language_persistent"]
            first = column[0]
            if any(not item.equals(first) for item in column):
                raise ValueError("同一示范的持续语言列表不一致")
            cache["persistent"] = first.as_py() or []
        cache["times"] = {
            name.removeprefix("pi_las.time_ns."): table[name].to_numpy()
            for name in time_columns
        }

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
