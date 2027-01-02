"""统一帧表、标注主轨和训练窗口的子任务起点。"""

from bisect import bisect_left
from functools import lru_cache
from pathlib import Path

import numpy as np
import pyarrow as pa


def read_tasks(table, total):
    """按 pandas 文本索引还原总任务，拒绝歧义、重复和不连续编号。"""
    names = {"task", "__index_level_0__"}.intersection(table.column_names)
    if len(names) != 1 or "task_index" not in table.column_names:
        raise ValueError("任务文本索引缺失或存在歧义")
    texts = table[names.pop()].to_pylist()
    ids = table["task_index"].to_pylist()
    if (
        len(ids) != total
        or any(type(i) is not int for i in ids)
        or set(ids) != set(range(total))
        or any(not isinstance(text, str) or not text.strip() for text in texts)
        or len(set(texts)) != len(texts)
    ):
        raise ValueError("任务表存在重复、缺失或空指令")
    return dict(zip(ids, texts, strict=True))


def start_frame(seconds, fps):
    """只吸收与帧时刻等值的 float32 舍入误差。"""
    nearest = round(seconds * fps)
    if float(np.float32(nearest / fps)) == seconds:
        return nearest
    return nearest if nearest / fps >= seconds else nearest + 1


def subtask_starts(episode):
    """指令可以在动作前生效。观察区间仍须覆盖实际帧。"""
    previous = -1
    previous_end = 0
    fps = episode.recording.fps
    for segment in episode.segments:
        text = segment.get("subtask", "").strip()
        at = segment.get("subtask_start")
        if at is not None and (
            not text or type(at) not in (float, int) or not previous_end <= at <= segment["start"]
        ):
            raise ValueError("子任务生效时间须在上一段结束与本段动作开始之间")
        previous_end = segment["end"]
        if not text:
            continue
        observed = start_frame(segment["start"], fps)
        start = observed if at is None else start_frame(at, fps)
        if start <= previous or observed >= min(
            episode.length, start_frame(segment["end"], fps)
        ):
            raise ValueError("子任务起点冲突或没有覆盖实际帧")
        yield start, text
        previous = start


def source_segments(items, timestamps, fps):
    """无平台动作标注时，从官方持续语言列表读取子任务。"""
    result = []
    duration = len(timestamps) / fps
    for item in items:
        if item["style"] != "subtask":
            continue
        stamp = item["timestamp"]
        if not np.isfinite(stamp) or stamp < 0:
            raise ValueError("子任务生效时间无效")
        t = bisect_left(timestamps, stamp) / fps
        if (
            not 0 <= t < duration
            or (result and result[-1]["start"] >= t)
            or not (item["content"] or "").strip()
        ):
            raise ValueError("子任务生效时间或内容无效")
        if result:
            result[-1]["end"] = t
        result.append(
            dict(start=t, end=duration, skill="", subtask=item["content"])
        )
    return result


def persistent_rows(episode, timestamps):
    """训练与导出共用当前主轨，保留计划、记忆及工具调用。"""
    items = [row for row in episode.persistent if row["style"] != "subtask"]
    for start, text in subtask_starts(episode):
        items.append(
            dict(
                role="assistant",
                content=text,
                style="subtask",
                timestamp=float(timestamps[start]),
            )
        )
    items.sort(
        key=lambda item: (item["timestamp"], item.get("style") or "", item["role"])
    )
    return items


@lru_cache(maxsize=1)
def subtask_recipe():
    """按需加载官方 Recipe，普通读数无需安装 LeRobot。"""
    from lerobot.datasets.recipe import load_recipe

    return load_recipe(Path(__file__).with_name("subtask.yaml"))


def persistent_column(episode, timestamps):
    """向同一示范的每帧广播完整列表。"""
    items = persistent_rows(episode, timestamps)
    fields = [
        pa.field("role", pa.string(), nullable=False),
        pa.field("content", pa.string()),
        pa.field("style", pa.string()),
        pa.field("timestamp", pa.float32(), nullable=False),
        pa.field("camera", pa.string()),
        pa.field(
            "tool_calls", pa.list_(pa.json_() if hasattr(pa, "json_") else pa.string())
        ),
    ]
    arrays = []
    for field in fields:
        values = [row.get(field.name) for row in items]
        if field.name == "tool_calls":
            values = pa.array(values, type=pa.list_(pa.string())).cast(field.type)
        arrays.append(pa.array(values, type=field.type))
    records = pa.StructArray.from_arrays(arrays, fields=fields)
    one = pa.ListArray.from_arrays([0, len(items)], records)
    return one.take(np.zeros(episode.length, dtype=np.int32))
