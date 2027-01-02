"""按不可变发布清单重建标准训练目录，视频与轨迹均按完整示范隔离。"""

import json
import re
import tempfile
from fractions import Fraction
from pathlib import Path

import av
import numpy as np
import pyarrow as pa
import pyarrow.parquet as pq

from .dataset import Dataset
from .depth import depth_info
from .language import persistent_column
from .scores import write_scores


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
        shape = rec.info["features"][camera]["shape"]
        if [stream.codec_context.height, stream.codec_context.width] != shape[:2]:
            raise ValueError("视频尺寸与声明不一致")
        seek = max(0.0, start - (stream.codec_context.has_b_frames + 2) / rec.fps)
        src.seek(int(seek / stream.time_base), stream=stream)
        depth = depth_info(rec.info["features"][camera])
        out = dst.add_stream("libx265" if depth else "libx264", rate=int(rec.fps))
        out.codec_context.width = stream.codec_context.width
        out.codec_context.height = stream.codec_context.height
        if depth:
            out.codec_context.pix_fmt = "gray12le"
            out.codec_context.options = {
                "preset": "fast",
                "x265-params": "lossless=1:log-level=error:pools=none",
            }
        else:
            odd = out.codec_context.width % 2 or out.codec_context.height % 2
            out.codec_context.pix_fmt = "yuv444p" if odd else "yuv420p"
            out.codec_context.options = {"preset": "veryfast", "crf": "0"}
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


def features_for(rec):
    """只声明重建后的特征和实际编码参数，禁止把机位名解释成目录。"""
    if not rec.cameras or not 1 <= rec.fps <= 1000 or int(rec.fps) != rec.fps:
        raise ValueError("标准训练目录需要图像和整数帧率")
    features = {
        key: value
        for key, value in rec.info["features"].items()
        if value["dtype"] != "video"
    }
    for key in ("index", "frame_index", "episode_index", "task_index", "timestamp"):
        dtype = "float32" if key == "timestamp" else "int64"
        features[key] = {"dtype": dtype, "shape": [1], "names": None}
    for key in ("observation.state", "action"):
        field = rec.info["features"].get(key)
        if not field or len(field["shape"]) != 1 or field["shape"][0] < 1:
            raise ValueError("标准训练目录需要状态和真实动作")
        names = field.get("names")
        if names and (len(names) != field["shape"][0] or len(set(names)) != len(names)):
            raise ValueError("状态或动作轴名有重复或维度不符，请核对录制")
        features[key] = {"dtype": "float32", "shape": field["shape"], "names": names}
        if "pi_las_units" in field:
            features[key]["pi_las_units"] = field["pi_las_units"]
    for name in rec.cameras:
        if not re.fullmatch(r"observation[.]images[.][A-Za-z0-9_.-]+", name):
            raise ValueError("机位名称不符合标准图像字段约定")
        h, w, channels = rec.info["features"][name]["shape"]
        original = rec.info["features"][name]
        depth = depth_info(original)
        if depth:
            features[name] = {
                **original,
                "info": {
                    **depth,
                    "video.codec": "hevc",
                    "video.extra_options": {"x265-params": "lossless=1"},
                },
            }
            continue
        if channels != 3 or min(w, h) < 1:
            raise ValueError("需要有效的 RGB 机位")
        features[name] = {
            "dtype": "video",
            "shape": [h, w, channels],
            "names": ["height", "width", "channels"],
            "info": {
                "video.width": w,
                "video.height": h,
                "video.channels": channels,
                "video.fps": int(rec.fps),
                "video.codec": "h264",
                "video.pix_fmt": "yuv444p" if w % 2 or h % 2 else "yuv420p",
                "has_audio": False,
                "is_depth_map": False,
            },
        }
    return features


def statistics(file, count, size):
    """训练值暂存于磁盘，每次只取一轴计算精确分位数和总体标准差。"""
    matrix = np.memmap(file, dtype=np.float32, mode="r", shape=(count, size))
    result = {k: [] for k in ("min", "max", "mean", "std", "q01", "q99")}
    for column in matrix.T:
        low, high = np.quantile(column.astype(np.float64), [0.01, 0.99])
        result["q01"].append(float(low))
        result["q99"].append(float(high))
        result["min"].append(float(column.min()))
        result["max"].append(float(column.max()))
        result["mean"].append(float(column.mean(dtype=np.float64)))
        result["std"].append(float(column.std(dtype=np.float64)))
    result["count"] = [count]
    return result


def write_split(episodes, root, schema=None, *, language=False):
    """每条示范单独分片。重排任务、帧号和视频偏移，每个目录独立统计。"""
    import pandas as pd

    (root / "meta/episodes/chunk-000").mkdir(parents=True)
    (root / "data").mkdir()
    tasks = {}
    selections = {}
    tools = None
    rows = []
    offset = 0
    for i, episode in enumerate(episodes):
        rec = episode.recording
        features = features_for(rec)
        if i == 0:
            tools = rec.info.get("tools")
        elif tools != rec.info.get("tools"):
            raise ValueError("语言工具声明不一致")
        if language or "language_persistent" in features:
            features["language_persistent"] = {
                "dtype": "language",
                "shape": [1],
                "names": None,
            }
        robot = rec.info.get("robot_type")
        if not robot:
            raise ValueError("请在数据源中注明实际机型")
        current = (robot, int(rec.fps), features)
        if schema is None:
            schema = current
        elif current != schema:
            raise ValueError("机型、帧率、分辨率或训练字段不一致，请核对数据源")
        states, actions, ids = episode.trajectory()
        indices = []
        for source_id in ids:
            text = rec.tasks[source_id]
            if not isinstance(text, str) or not text.strip():
                raise ValueError("示范缺少任务指令")
            indices.append(tasks.setdefault(text, len(tasks)))
        n = episode.length
        chunk, number = divmod(i, 1000)
        part = f"chunk-{chunk:03d}/file-{number:03d}"
        path = root / "data" / (part + ".parquet")
        path.parent.mkdir(exist_ok=True)
        table = episode.dataset._cache["current"]
        selections.setdefault(rec, {})[episode.index] = (
            i,
            offset,
            episode.row["dataset_from_index"],
            n,
        )
        columns = {
            "index": np.arange(offset, offset + n, dtype=np.int64),
            "frame_index": np.arange(n, dtype=np.int64),
            "episode_index": np.full(n, i, dtype=np.int64),
            "timestamp": table["timestamp"].to_numpy().astype("float32"),
            "task_index": np.asarray(indices, dtype=np.int64),
        }
        for key, field in features.items():
            if (
                key in columns
                or key in ("observation.state", "action", "language_persistent")
                or field["dtype"] == "video"
            ):
                continue
            columns[key] = table[key]
        if "language_persistent" in features:
            columns["language_persistent"] = persistent_column(
                episode, columns["timestamp"]
            )
        for key, values in (("observation.state", states), ("action", actions)):
            columns[key] = pa.FixedSizeListArray.from_arrays(
                values.ravel(), values.shape[1]
            )
            with (root / key).open("ab") as file:
                values.tofile(file)
        pq.write_table(pa.table(columns), path)
        row = {
            "episode_index": i,
            "length": n,
            "tasks": list(dict.fromkeys(rec.tasks[k] for k in ids)),
            "dataset_from_index": offset,
            "dataset_to_index": offset + n,
            "data/chunk_index": chunk,
            "data/file_index": number,
            "meta/episodes/chunk_index": 0,
            "meta/episodes/file_index": 0,
            # 原始标注留在示范索引，逐帧子任务单独写入语言列，保留任务与控制监督。
            "pi_las/review_required": episode.review_required,
            "pi_las/timeline_source": episode.timeline_source or "",
            "pi_las/annotations": json.dumps(episode.annotations, ensure_ascii=False),
            "pi_las/action_segments": json.dumps(episode.segments, ensure_ascii=False),
            "pi_las/supplements": json.dumps(
                episode.label.get("supplements", []), ensure_ascii=False
            ),
        }
        for key, values in (("observation.state", states), ("action", actions)):
            for metric, fn in (
                ("min", np.min),
                ("max", np.max),
                ("mean", np.mean),
                ("std", np.std),
            ):
                row[f"stats/{key}/{metric}"] = fn(
                    values.astype(np.float64), axis=0
                ).tolist()
            row[f"stats/{key}/count"] = [n]
        for camera in rec.cameras:
            video(episode, camera, root / "videos" / camera / (part + ".mp4"))
            key = f"videos/{camera}/"
            row[key + "chunk_index"] = chunk
            row[key + "file_index"] = number
            row[key + "from_timestamp"] = 0.0
            row[key + "to_timestamp"] = n / rec.fps
        rows.append(row)
        offset += n
    if not rows:
        raise ValueError("发布选集没有可导出的示范")
    robot, fps, features = schema
    info = {
        "codebase_version": "v3.0",
        "robot_type": robot,
        "fps": fps,
        "features": features,
        "total_frames": offset,
        "total_episodes": len(rows),
        "total_tasks": len(tasks),
        "chunks_size": 1000,
        "data_files_size_in_mb": 100,
        "video_files_size_in_mb": 200,
        "data_path": "data/chunk-{chunk_index:03d}/file-{file_index:03d}.parquet",
        "video_path": "videos/{video_key}/chunk-{chunk_index:03d}/file-{file_index:03d}.mp4",
        "splits": {"train": f"0:{len(rows)}"},
    }
    if tools is not None:
        info["tools"] = tools
    write_scores(root, selections)
    (root / "meta/info.json").write_text(json.dumps(info), encoding="utf-8")
    pq.write_table(
        pa.Table.from_pylist(rows), root / "meta/episodes/chunk-000/file-000.parquet"
    )
    pd.DataFrame(
        {"task_index": list(tasks.values())}, index=pd.Index(list(tasks), name="task")
    ).to_parquet(root / "meta/tasks.parquet", engine="pyarrow")
    stats = {}
    for key in ("observation.state", "action"):
        stats[key] = statistics(root / key, offset, features[key]["shape"][0])
        (root / key).unlink()
    (root / "meta/stats.json").write_text(
        json.dumps(stats, allow_nan=False), encoding="utf-8"
    )
    with Dataset.open_lerobot(root) as verified:
        for episode in verified.episodes:
            episode.frame(0)
            episode.frame(episode.length - 1)
    return schema


def export_lerobot(plan, directory):
    """在目标同级临时目录内构建，所有分组读回通过后才交付。"""
    target = Path(directory).expanduser()
    if target.exists() or target.is_symlink():
        raise FileExistsError("请选择未使用的导出目录")
    target.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=target.parent) as temp:
        root = Path(temp) / "dataset"
        sources = plan.manifest["sources"]
        language = plan.manifest.get("quality", {}).get("subtask_frames", 0) > 0
        groups = set()
        validation = set()
        for source in sources:
            layouts = source.get("groups")
            if layouts is not None and len(layouts) != len(source["lengths"]):
                raise ValueError("分组数量与发布示范不符")
            for split, selected in (("train", groups), ("validation", validation)):
                for i in source[split]:
                    group = layouts[i] if layouts is not None else 1
                    if type(group) is not int or group < 1:
                        raise ValueError("发布分组无效")
                    selected.add(group)
        if not groups or not validation.issubset(groups):
            raise ValueError("存在缺少训练示范的数据组")
        for group in sorted(groups):
            folder = root if len(groups) == 1 else root / f"group-{group:03d}"
            options = {"group": group} if len(groups) > 1 else {}
            schema = write_split(
                plan.episodes("train", **options), folder / "train", language=language
            )
            if group in validation:
                write_split(
                    plan.episodes("validation", **options),
                    folder / "validation",
                    schema,
                    language=language,
                )
        receipt = {k: plan.manifest[k] for k in ("plan_id", "revision")}
        receipt["sources"] = [
            {
                k: source[k]
                for k in ("alias", "train", "validation", "excluded", "groups")
                if k in source
            }
            for source in plan.manifest["sources"]
        ]
        (root / "release.json").write_text(json.dumps(receipt), encoding="utf-8")
        root.rename(target)
    return target
