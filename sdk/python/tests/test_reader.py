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
