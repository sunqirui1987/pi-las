"""将 SO-101 正面、腕部双机位示范按计划分别写为独立训练和验证根。"""

import argparse
import json
import tempfile
from fractions import Fraction
from itertools import chain
from pathlib import Path

import av
import numpy as np
import pyarrow as pa
import pyarrow.parquet as pq
from check_data import connect
from pilas_dataset import Dataset, lingbot_input

CAMERAS = ["observation.images.front", "observation.images.wrist"]
AXES = [
    "shoulder_pan.pos",
    "shoulder_lift.pos",
    "elbow_flex.pos",
    "wrist_flex.pos",
    "wrist_roll.pos",
    "gripper.pos",
]


def video(episode, camera, target):
    """只编码索引内的画面，避免训练和验证共享包含对方示范的 MP4。"""
    rec = episode.recording
    prefix = "videos/" + camera + "/"
    start = episode.row[prefix + "from_timestamp"]
    end = episode.row[prefix + "to_timestamp"]
    target.parent.mkdir(parents=True, exist_ok=True)
    with (
        rec.open_shard(episode.row, camera) as handle,
        av.open(handle) as src,
        av.open(str(target), "w") as dst,
    ):
        stream = src.streams.video[0]
        src.seek(int(start / stream.time_base), stream=stream)
        out = dst.add_stream("libx264", rate=int(rec.fps))
        out.codec_context.width = stream.codec_context.width
        out.codec_context.height = stream.codec_context.height
        out.codec_context.pix_fmt = "yuv420p"
        out.codec_context.options = {"preset": "veryfast", "crf": "18"}
        count = 0
        for frame in src.decode(stream):
            if frame.time < start - 1e-6:
                continue
            if frame.time >= end - 1e-6 or count == episode.length:
                break
            if abs(frame.time - start - count / rec.fps) > 0.5 / rec.fps:
                raise ValueError("机位存在丢帧或时钟漂移")
            # 原 MP4 的时基与新编码器不同，每个示范从零重新编号。
            frame.time_base = Fraction(1, int(rec.fps))
            frame.pts = count
            for packet in out.encode(frame):
                dst.mux(packet)
            count += 1
        for packet in out.encode():
            dst.mux(packet)
        if count != episode.length:
            raise ValueError("视频帧未覆盖指定示范")


def accumulate(previous, values):
    """分批累加训练统计，避免把所有轨迹驻留内存。"""
    values = values.astype("float64")
    current = [
        len(values),
        values.sum(0),
        (values**2).sum(0),
        values.min(0),
        values.max(0),
    ]
    if previous is None:
        return current
    return [
        previous[0] + current[0],
        previous[1] + current[1],
        previous[2] + current[2],
        np.minimum(previous[3], current[3]),
        np.maximum(previous[4], current[4]),
    ]


def stats(values):
    """只使用训练子集计算逐轴基础统计，正式归一化文件由目标训练器生成。"""
    count, total, square, minimum, maximum = values
    mean = total / count
    return {
        "mean": mean.tolist(),
        "std": np.sqrt(np.maximum(0, square / count - mean**2)).tolist(),
        "min": minimum.tolist(),
        "max": maximum.tolist(),
        "count": [count],
    }


def write_split(episodes, root, training_stats=None):
    """重排示范、任务和全局索引，训练根和验证根使用同一套训练集统计。"""
    (root / "meta/episodes/chunk-000").mkdir(parents=True)
    (root / "data").mkdir()
    first = next(episodes)
    info = first.recording.info.copy()
    keys = [
        "action",
        "observation.state",
        "timestamp",
        "frame_index",
        "episode_index",
        "index",
        "task_index",
        *CAMERAS,
    ]
    info["features"] = {k: info["features"][k] for k in keys}
    tasks = {}
    rows = []
    offset = 0
    vectors = {"observation.state": None, "action": None}
    for i, episode in enumerate(chain([first], episodes)):
        rec = episode.recording
        if rec.fps != int(rec.fps) or rec.fps != info["fps"] or rec.cameras != CAMERAS:
            raise ValueError("此模板仅支持同一整数帧率及 front、wrist 两个机位")
        if any(
            rec.info["features"][k]["shape"] != info["features"][k]["shape"]
            for k in CAMERAS
        ):
            raise ValueError("同机位分辨率不同，请分开处理")
        if any(rec.info["features"][k].get("names") != AXES for k in vectors):
            raise ValueError("该模板要求 SO-101 原始关节位置顺序")
        states, actions, ids = episode.trajectory()
        if len(set(ids)) != 1:
            raise ValueError("LingBot 示例需要每条示范一个任务")
        instruction = rec.tasks[ids[0]]
        task = tasks.setdefault(instruction, len(tasks))
        n = episode.length
        chunk, number = divmod(i, 1000)
        part = f"chunk-{chunk:03d}/file-{number:03d}"
        data_path = root / "data" / (part + ".parquet")
        data_path.parent.mkdir(exist_ok=True)
        data = pa.table(
            {
                "index": np.arange(offset, offset + n),
                "frame_index": np.arange(n),
                "episode_index": np.full(n, i),
                "timestamp": (np.arange(n) / rec.fps).astype("float32"),
                "task_index": np.full(n, task),
                "observation.state": pa.FixedSizeListArray.from_arrays(
                    states.ravel(), 6
                ),
                "action": pa.FixedSizeListArray.from_arrays(actions.ravel(), 6),
            }
        )
        pq.write_table(data, data_path)
        if training_stats is None:
            vectors["observation.state"] = accumulate(
                vectors["observation.state"], states
            )
            vectors["action"] = accumulate(vectors["action"], actions)
        row = {
            "episode_index": i,
            "length": n,
            "tasks": [instruction],
            "dataset_from_index": offset,
            "dataset_to_index": offset + n,
            "data/chunk_index": chunk,
            "data/file_index": number,
            "meta/episodes/chunk_index": 0,
            "meta/episodes/file_index": 0,
        }
        for camera in CAMERAS:
            video(episode, camera, root / "videos" / camera / (part + ".mp4"))
            key = f"videos/{camera}/"
            row.update(
                {
                    key + "chunk_index": chunk,
                    key + "file_index": number,
                    key + "from_timestamp": 0.0,
                    key + "to_timestamp": n / rec.fps,
                }
            )
        rows.append(row)
        offset += n
    info.update(
        total_frames=offset,
        total_episodes=len(rows),
        total_tasks=len(tasks),
        chunks_size=1000,
        splits={"train": f"0:{len(rows)}"},
    )
    (root / "meta/info.json").write_text(json.dumps(info), encoding="utf-8")
    pq.write_table(
        pa.Table.from_pylist(rows), root / "meta/episodes/chunk-000/file-000.parquet"
    )
    import pandas as pd

    pd.DataFrame({"task_index": list(tasks.values())}, index=list(tasks)).to_parquet(
        root / "meta/tasks.parquet"
    )
    if training_stats is None:
        training_stats = {k: stats(v) for k, v in vectors.items()}
    (root / "meta/stats.json").write_text(json.dumps(training_stats), encoding="utf-8")
    with Dataset.open_lerobot(root) as verified:
        for episode in verified.episodes:
            episode.frame(0)
            episode.frame(episode.length - 1)
    return training_stats


def mapping():
    """示例明确使用绝对位置，实际训练前必须与采集控制模式核对。"""
    result = {
        "images": [
            {"observation.images.camera_top": {"origin_keys": CAMERAS[0]}},
            {"observation.images.camera_wrist_left": {"origin_keys": CAMERAS[1]}},
        ]
    }
    for section, field in [("states", "observation.state"), ("actions", "action")]:
        result[section] = []
        for joint, start, end in [("arm.position", 0, 5), ("effector.position", 5, 6)]:
            config = {"origin_keys": [{field: {"start": start, "end": end}}]}
            if section == "actions":
                config["subtract_state"] = False
            result[section].append({field + "." + joint: config})
    return result


def main():
    """默认试读首个窗口。显式转换时原子生成配置和数据根。"""
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--convert", action="store_true", help="完整转换到本地，需预留磁盘"
    )
    args = parser.parse_args()
    if not args.convert:
        sample = lingbot_input(next(connect().windows()))
        print("灵波字段与形状", {k: v.shape for k, v in sample.items() if k != "task"})
        return
    target = Path("lingbot-data")
    if target.exists():
        raise FileExistsError("请先移走已有 lingbot-data 目录")
    plan = connect()
    with tempfile.TemporaryDirectory(dir=".") as temp:
        root = Path(temp)
        norm = write_split(plan.episodes("train"), root / "train")
        validation = plan.episodes("validation")
        if any(s["validation"] for s in plan.manifest["sources"]):
            write_split(validation, root / "validation", norm)
        (root / "pilas_so101.yaml").write_text(
            json.dumps(mapping(), indent=2), encoding="utf-8"
        )
        root.rename(target)
    print(
        "请核对 pilas_so101.yaml 和本地训练配置，再用目标训练器在 train 目录计算归一化统计。"
    )


if __name__ == "__main__":
    main()
