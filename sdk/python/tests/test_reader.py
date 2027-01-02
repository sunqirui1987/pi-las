"""使用本地生成的 V3 分片检验训练窗口、来源还原和清单失败路径。"""

import json
from hashlib import sha256

import pyarrow as pa
import pyarrow.parquet as pq
import pytest
from pilas_dataset import Dataset


def write_json(path, value):
    """按 UTF-8 编码写出独立测试目录内的元数据。"""
    path.write_text(json.dumps(value), encoding="utf-8")


def recording(root, *, action=True):
    """两条示范共用一个文件，第一条在第三帧切换指令。"""
    (root / "meta/episodes/chunk-000").mkdir(parents=True)
    (root / "data/chunk-000").mkdir(parents=True)
    fields = {"observation.state": {"dtype": "float32", "shape": [1]}}
    if action:
        fields["action"] = {"dtype": "float32", "shape": [1]}
    write_json(
        root / "meta/info.json",
        {
            "codebase_version": "v3.0",
            "fps": 10,
            "total_tasks": 2,
            "total_episodes": 2,
            "total_frames": 8,
            "features": fields,
        },
    )
    pq.write_table(
        pa.table({"task_index": [0, 1], "__index_level_0__": ["抓住", "松开"]}),
        root / "meta/tasks.parquet",
    )
    pq.write_table(
        pa.table(
            {
                "episode_index": [0, 1],
                "length": [4, 4],
                "dataset_from_index": [0, 4],
                "dataset_to_index": [4, 8],
                "data/chunk_index": [0, 0],
                "data/file_index": [0, 0],
                "pi_las/action_segments": [
                    json.dumps([{"start": 0.1, "end": 0.3}]),
                    "[]",
                ],
            }
        ),
        root / "meta/episodes/chunk-000/file-000.parquet",
    )
    columns = {
        "index": list(range(8)),
        "episode_index": [0] * 4 + [1] * 4,
        "frame_index": list(range(4)) * 2,
        "task_index": [0, 0, 1, 1] + [0] * 4,
        "timestamp": [0.0, 0.1, 0.2, 0.3] * 2,
        "observation.state": list(range(8)),
    }
    if action:
        columns["action"] = list(range(10, 18))
    pq.write_table(pa.table(columns), root / "data/chunk-000/file-000.parquet")
    labels = [
        json.dumps(
            {
                "episode": {"episode_index": i},
                "sample_id": f"{root.name}-{i}",
                "input_revision": f"r{i}",
            }
        )
        for i in range(2)
    ]
    (root / "meta/annotations.jsonl").write_text("\n".join(labels), encoding="utf-8")


def manifest(root, **extra):
    """构造带实际文件摘要的单来源或多来源成功清单。"""
    files = []
    for path in root.rglob("*"):
        if path.is_file() and path.name != "_SUCCESS.json":
            files.append(
                {
                    "path": path.relative_to(root).as_posix(),
                    "size": path.stat().st_size,
                    "sha256": sha256(path.read_bytes()).hexdigest(),
                }
            )
    value = {"dataset_id": "ds", "episodes": 2, "files": files, **extra}
    write_json(root / "_SUCCESS.json", value)
    return value


def test_windows(tmp_path):
    """历史观测、尾部补齐和步长都不得跨任务或示范。"""
    recording(tmp_path)
    with Dataset.open_lerobot(tmp_path) as ds:
        episode = ds.episode(0)
        assert episode.frame(1).segment and episode.frame(3).segment is None
        assert episode.frame(2).instruction == "松开"
        with pytest.raises(ValueError):
            episode.frame(0).action[0] = 99
        with pytest.raises(IndexError):
            episode.frame(4)
        assert len(ds.windows(horizon=2)) == 5
        samples = ds.windows(history=2, horizon=3, stride=2, tail="pad")
        assert len(samples) == 4
        assert samples[0].actions[:, 0].tolist() == [11, 0, 0]
        assert samples[1].valid.tolist() == [True, False, False]
        assert samples[2].episode == 1
        assert samples[2].state[:, 0].tolist() == [4, 5]
        assert samples[3].frame == 3
        with pytest.raises(IndexError):
            samples[4]


def test_subtask_windows(tmp_path):
    """覆盖空档、同名相邻子任务、跨总任务、短段、尾部补齐和零窗口。"""
    recording(tmp_path)
    with Dataset.open_lerobot(tmp_path) as ds:
        first, second = ds.episodes
        first.segments = [{"start": 0.1, "end": 0.3, "subtask": "移到杯子上方"}]
        second.segments = [
            {"start": 0, "end": 0.2, "subtask": "靠近"},
            {"start": 0.2, "end": 0.3, "subtask": "靠近"},
            {"start": 0.3, "end": 0.4, "description": "方块掉落"},
        ]
        plain = ds.windows(horizon=2)
        assert len(plain) == 5 and plain[0].instruction == "抓住"
        assert plain[0].subtask == ""
        short = ds.windows(horizon=2, use_subtasks=True)
        assert len(short) == 3 and short.dropped == 5
        assert short[0].actions[:, 0].tolist() == [12, 13]
        padded = ds.windows(horizon=2, use_subtasks=True, tail="pad")
        assert len(padded) == 8
        assert [sample.instruction for sample in padded][:4] == [
            "抓住",
            "抓住\n移到杯子上方",
            "松开\n移到杯子上方",
            "松开\n移到杯子上方",
        ]
        assert padded[5].valid.tolist() == [True, False]
        assert padded[6].actions[:, 0].tolist() == [16, 17]
        assert padded[7].instruction == "抓住\n靠近"
        assert len(ds.windows(horizon=3, use_subtasks=True)) == 0
        assert len(ds.windows(history=2, horizon=1, use_subtasks=True)) == 3
        second.segments = []
        assert len(ds.windows(episodes=[1], horizon=2, use_subtasks=True)) == 3


def test_operator_outputs(tmp_path):
    """物品与质检均可按算子取回，后续版本不静默覆盖主来源。"""
    recording(tmp_path)
    with Dataset.open_lerobot(tmp_path) as ds:
        episode = ds.episode(0)
        item = {
            "id": "item",
            "name": "红杯",
            "interactions": [{"start": 0.1, "end": 0.2}],
        }
        objects = {"objects": [{"category": "杯子", "instances": [item]}]}
        episode.annotations = [
            {
                "operator_id": "embodied_object_recognition",
                "kind": "objects",
                "text": json.dumps(objects),
            }
        ]
        assert next(episode.interactions(1))["name"] == "红杯"
        assert not list(episode.interactions(2))
        for name in (
            "las_embodied_precheck",
            "las_video_depth",
            "embodied_annotation_quality_check",
            "embodied_sop_timeline",
            "embodied_action_timeline",
        ):
            entry = {"operator_id": name, "value_type": "object", "text": "{}"}
            episode.label["supplements"] = [{"sample": {"annotations": [entry]}}]
            assert not episode.operator_outputs(name)
            assert episode.operator_outputs(name, include_supplements=True) == [{}]


def test_no_action(tmp_path):
    """无真实动作仍可读取，不允许将标注转为控制监督。"""
    recording(tmp_path, action=False)
    with Dataset.open_lerobot(tmp_path) as ds:
        assert ds.episode(0).frame(0).action is None
        with pytest.raises(ValueError, match="缺少"):
            ds.windows()


def test_integrity(tmp_path):
    """拒绝相同长度的损坏文件和指向根目录外的路径。"""
    recording(tmp_path)
    doc = manifest(tmp_path)
    file = tmp_path / "meta/info.json"
    file.write_bytes(b"x" * file.stat().st_size)
    with pytest.raises(ValueError, match="SHA-256"):
        Dataset.open_export(tmp_path)
    doc["files"][0]["path"] = "../extra"
    write_json(tmp_path / "_SUCCESS.json", doc)
    with pytest.raises(ValueError, match="非法相对路径"):
        Dataset.open_export(tmp_path)


def test_sources(tmp_path):
    """来源内部编号可重复，交付映射必须精确覆盖每条示范。"""
    for key in ["a", "b"]:
        recording(tmp_path / key)
    origins = [{"source_key": key, "episode": i} for i in [1, 0] for key in ["b", "a"]]
    doc = manifest(
        tmp_path, episodes=4, sources={"a": "a/", "b": "b/"}, origins=origins
    )
    with Dataset.open_export(tmp_path) as ds:
        assert [(e.source, e.index) for e in ds.episodes] == [
            ("b", 1),
            ("a", 1),
            ("b", 0),
            ("a", 0),
        ]
    origins[0] = origins[1]
    write_json(tmp_path / "_SUCCESS.json", doc)
    with pytest.raises(ValueError, match="映射"):
        Dataset.open_export(tmp_path)


def test_release_groups(tmp_path, monkeypatch):
    """未知机型与单相机也能导出。共享分片中的验证帧不影响训练统计。"""
    import av
    import numpy as np
    from pilas_dataset import StreamingPlan

    camera = "observation.images.overhead"
    plan = object.__new__(StreamingPlan)
    sources = []
    roots = {}
    for group in (1, 2):
        alias = f"set-{group:02d}"
        sources.append(
            {
                "alias": alias,
                "lengths": [4, 4],
                "groups": [group, group],
                "train": [0],
                "validation": [1],
                "excluded": [],
            }
        )
        root = tmp_path / alias
        roots[alias] = root
        recording(root)
        info = json.loads((root / "meta/info.json").read_bytes())
        info["robot_type"] = f"arm-{group}"
        info["features"][camera] = {"dtype": "video", "shape": [16, 16, 3]}
        write_json(root / "meta/info.json", info)
        index = root / "meta/episodes/chunk-000/file-000.parquet"
        rows = pq.read_table(index).to_pylist()
        rows[0]["pi_las/action_segments"] = json.dumps(
            [{"start": 0.1, "end": 0.3, "subtask": "夹住杯子"}]
        )
        rows[0]["pi_las/annotations"] = json.dumps([{"id": "pick", "text": "抓住"}])
        rows[0]["pi_las/review_required"] = True
        rows[1]["pi_las/review_required"] = False
        rows[1]["pi_las/annotations"] = "[]"
        for i, row in enumerate(rows):
            prefix = f"videos/{camera}/"
            row[prefix + "chunk_index"] = 0
            row[prefix + "file_index"] = 0
            row[prefix + "from_timestamp"] = i * 0.4
            row[prefix + "to_timestamp"] = (i + 1) * 0.4
        pq.write_table(pa.Table.from_pylist(rows), index)
        path = root / "videos" / camera / "chunk-000/file-000.mp4"
        path.parent.mkdir(parents=True)
        with av.open(str(path), "w") as dst:
            stream = dst.add_stream("libx264", rate=10)
            stream.codec_context.width = 16
            stream.codec_context.height = 16
            stream.codec_context.pix_fmt = "yuv420p"
            for i in range(8):
                pixels = np.full((16, 16, 3), i * 30, dtype=np.uint8)
                frame = av.VideoFrame.from_ndarray(pixels, format="rgb24")
                for packet in stream.encode(frame):
                    dst.mux(packet)
            for packet in stream.encode():
                dst.mux(packet)
    plan.manifest = {
        "plan_id": "fixture",
        "revision": "r1",
        "sources": sources,
        "horizon": 2,
        "quality": {"subtask_frames": 4},
    }

    def local(source):
        """以测试分片替代网络传输，保留 SDK 的真实分组和筛选。"""
        return Dataset.open_lerobot(roots[source["alias"]])

    monkeypatch.setattr(plan, "_dataset", local)
    with pytest.raises(ValueError, match="分组"):
        plan.window_counts(use_subtasks=True, horizon=2)
    assert plan.window_counts(use_subtasks=True, group=1, horizon=2, tail="pad") == {
        "available": 4,
        "dropped": 0,
    }
    root = plan.export_lerobot(tmp_path / "published")
    for group in (1, 2):
        folder = root / f"group-{group:03d}"
        stats = (folder / "train/meta/stats.json").read_bytes()
        validation_stats = json.loads(
            (folder / "validation/meta/stats.json").read_bytes()
        )
        assert validation_stats["action"]["mean"] == [15.5]
        assert json.loads(stats)["action"]["q99"] == pytest.approx([12.97])
        with Dataset.open_lerobot(folder / "train") as training:
            assert len(training) == 1
            episode = training.episode(0)
            assert episode.recording.info["robot_type"] == f"arm-{group}"
            assert episode.frame(0).instruction == "抓住"
            assert episode.frame(3).instruction == "松开"
            assert episode.annotations == [{"id": "pick", "text": "抓住"}]
            assert episode.review_required
            assert episode.frame(1).segment["subtask"] == "夹住杯子"
            rows = pq.read_table(folder / "train/data/chunk-000/file-000.parquet")[
                "language_persistent"
            ].to_pylist()
            assert all(row == rows[0] for row in rows)
            assert rows[0][0]["timestamp"] == pytest.approx(0.1)
            assert episode.frame(3).subtask == "夹住杯子"
            assert rows[1][0]["content"] == "夹住杯子"
            assert episode.frame(3).segment is None
        with Dataset.open_lerobot(folder / "validation") as validation:
            assert not validation.episode(0).review_required
            assert validation.episode(0).annotations == []
            assert validation.episode(0).segments == []
            assert validation.episode(0).frame(0).action[0] == 14
            assert validation.episode(0).frame(0).images[camera].mean() > 100
    with pytest.raises(FileExistsError):
        plan.export_lerobot(root)
    with pytest.raises(ValueError, match="指定"):
        next(plan.windows())
    sources[1]["groups"] = [2, 3]
    with pytest.raises(ValueError, match="训练示范"):
        plan.export_lerobot(tmp_path / "incomplete")
    assert not (tmp_path / "incomplete").exists()


def test_official_language(tmp_path):
    """仅含官方字段的帧表能解析命名任务索引、持续指令和单帧事件。"""
    recording(tmp_path)
    path = tmp_path / "meta/info.json"
    info = json.loads(path.read_text())
    for key in ("language_persistent", "language_events"):
        info["features"][key] = {"dtype": "language", "shape": [1], "names": None}
    write_json(path, info)
    path = tmp_path / "meta/tasks.parquet"
    pq.write_table(pa.table({"task_index": [0, 1], "task": ["抓住", "松开"]}), path)
    path = tmp_path / "meta/episodes/chunk-000/file-000.parquet"
    pq.write_table(pq.read_table(path).drop(["pi_las/action_segments"]), path)
    path = tmp_path / "data/chunk-000/file-000.parquet"
    steps = [
        dict(role="assistant", style="subtask", content="接近", timestamp=0.0),
        dict(role="assistant", style="subtask", content="抓取", timestamp=0.2),
    ]
    question = dict(role="user", style="vqa", content="抓稳了吗？")
    table = pq.read_table(path)
    # 原始时间略晚于名义帧时刻，直接按 fps 向上取整会错误地晚一帧。
    stamps = table["timestamp"].to_pylist()
    stamps[2] = steps[1]["timestamp"] = 0.20000004
    table = table.set_column(table.column_names.index("timestamp"), "timestamp", pa.array(stamps))
    table = table.append_column("language_persistent", pa.array([steps] * 4 + [[]] * 4))
    table = table.append_column("language_events", pa.array([[], [], [question]] + [[]] * 5))
    pq.write_table(table, path)
    with Dataset.open_lerobot(tmp_path) as ds:
        first, second = ds.episodes
        assert [step["skill"] for step in first.segments] == ["", ""]
        assert first.frame(1).subtask == "接近"
        assert first.frame(2).subtask == "抓取"
        assert first.frame(2).language_events == (question,)
        assert first.frame(3).language_events == ()
        assert first.frame(3).instruction == "松开"
        assert second.frame(0).subtask == ""
        first.segments = []
        assert first.frame(3).subtask == ""


def test_independent_instruction_start(tmp_path):
    """提前发出指令不改变观测，空档延续且训练窗口不能穿过下一条指令。"""
    from pilas_dataset.language import persistent_column

    recording(tmp_path)
    with Dataset.open_lerobot(tmp_path) as ds:
        ep = ds.episodes[0]
        ep.segments = [
            dict(start=0.1, end=0.2, subtask_start=0, subtask="夹住杯子"),
            dict(start=0.3, end=0.4, subtask_start=0.2, subtask="移动杯子"),
        ]
        assert ep.frame(0).segment is None
        assert ep.frame(0).subtask == ep.frame(1).subtask == "夹住杯子"
        assert ep.frame(2).segment is None
        assert ep.frame(2).subtask == ep.frame(3).subtask == "移动杯子"
        assert [s.frame for s in ds.windows(episodes=[0], horizon=2, use_subtasks=True)] == [0, 2]
        rows = persistent_column(ep, [0, 0.1, 0.20000004, 0.3]).to_pylist()
        assert rows[0] == rows[3]
        assert rows[0][1]["timestamp"] == pa.scalar(0.20000004, pa.float32()).as_py()
        for bad in (-1, 0.1, 0.31):
            ep.segments[1]["subtask_start"] = bad
            with pytest.raises(ValueError, match="子任务生效时间"):
                ep.frame(3)


def test_lerobot_subtask_recipe(tmp_path):
    """官方渲染器使用当前版本主轨，跳过首条指令前的帧。"""
    pytest.importorskip("lerobot.datasets.language_render")
    from lerobot.utils.constants import MESSAGES_RENDERED

    recording(tmp_path)
    with Dataset.open_lerobot(tmp_path) as ds:
        ep = ds.episodes[0]
        ep.segments = [dict(start=0.2, end=0.3, subtask_start=0.1, subtask="夹住杯子")]
        assert ep.render_subtask(0) is None
        for i in (1, 2, 3):
            sample = ep.render_subtask(i)
            assert sample["message_streams"] == ["high_level", "low_level"]
            assert sample["target_message_indices"] == [1]
            assert sample[MESSAGES_RENDERED] == [
                {"role": "user", "content": ep.frame(i).instruction},
                {"role": "assistant", "content": "夹住杯子"},
            ]
        ep.segments = []
        assert ep.render_subtask(3) is None
