"""核对当前发布的两组独立根、全局统计和标准数据加载器读回结果。"""

import json
import sys
from pathlib import Path

import numpy as np


def verify_originals(data, sources, split, originals):
    """按发布清单回查本地原始数据，逐帧比较完整数值与指令，并抽查每条示范的画面。"""
    from pilas_dataset import Dataset

    position = 0
    for source, directory in zip(sources, originals, strict=True):
        with Dataset.open_lerobot(directory) as original:
            selected = source["train"] + source["validation"]
            assert sorted(selected) == list(range(len(original)))
            for index in source[split]:
                before = original.episode(index)
                after = data.episode(position)
                position += 1
                x, y, tasks = before.trajectory()
                states, actions, ids = after.trajectory()
                np.testing.assert_array_equal(states, x)
                np.testing.assert_array_equal(actions, y)
                assert [before.recording.tasks[k] for k in tasks] == [
                    after.recording.tasks[k] for k in ids
                ]
                for t in (0, before.length // 2, before.length - 1):
                    old = before.frame(t).images
                    new = after.frame(t).images
                    assert old.keys() == new.keys()
                    for key in old:
                        # H.264 重编码会改变像素，按整帧平均绝对误差检查错机位和跨示范。
                        assert np.abs(old[key].astype(np.int16) - new[key]).mean() < 10
    assert position == len(data)


def verify(root, official, originals):
    """训练统计逐轴与实际训练样本比对，验证目录不得混入其他示范。"""
    receipt = json.loads((root / "release.json").read_bytes())
    stats = json.loads((root / "train/meta/stats.json").read_bytes())
    for split in ("train", "validation"):
        count = sum(len(s[split]) for s in receipt["sources"])
        folder = root / split
        if not count:
            assert not folder.exists()
            continue
        assert stats == json.loads((folder / "meta/stats.json").read_bytes())
        if official:
            from lerobot.datasets.lerobot_dataset import LeRobotDataset

            data = LeRobotDataset("local/pilas", root=folder, video_backend="pyav")
            assert data.num_episodes == count
            if "--subtasks" in sys.argv:
                from lerobot.datasets.language_render import active_at

                assert "language_persistent" in data.meta.features
                assert data[0]["language_persistent"] == []
                assert data[1]["task"] == "闭合夹爪"
                assert data[1]["language_persistent"][0]["content"] == "靠近方块"
                assert data[3]["language_persistent"][0]["content"] == "夹住方块"
                assert data[5]["language_persistent"] == []
                for i, expected in enumerate(
                    [None, "靠近方块", "靠近方块", "夹住方块", "夹住方块", None]
                ):
                    frame = data[i]
                    active = active_at(
                        float(frame["timestamp"]),
                        persistent=frame["language_persistent"],
                        style="subtask",
                    )
                    assert (active and active["content"]) == expected
            for index in (0, len(data) - 1):
                sample = data[index]
                assert sample["task"].strip()
                assert sample["action"].numel() == len(stats["action"]["mean"])
                assert sample["observation.state"].numel() == len(
                    stats["observation.state"]["mean"]
                )
                for name in ("front", "wrist"):
                    assert sample["observation.images." + name].shape[0] == 3
            continue
        from pilas_dataset import Dataset

        with Dataset.open_lerobot(folder) as data:
            assert len(data) == count
            if originals:
                verify_originals(data, receipt["sources"], split, originals)
            if split == "train":
                for key, pos in (("observation.state", 0), ("action", 1)):
                    values = np.concatenate(
                        [e.trajectory()[pos] for e in data.episodes]
                    )
                    assert stats[key]["count"] == [len(values)]
                    for name, q in (("q01", 0.01), ("q99", 0.99)):
                        want = np.quantile(values.astype(np.float64), q, axis=0)
                        np.testing.assert_allclose(stats[key][name], want)


if __name__ == "__main__":
    verify(
        Path(sys.argv[1]),
        "--official" in sys.argv,
        [arg for arg in sys.argv[2:] if not arg.startswith("--")],
    )
