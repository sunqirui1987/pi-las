"""交叉核对原始录制、工作流结果、去重版本和标准目录内的每个控制周期。"""

import os
import subprocess
import sys
from pathlib import Path

import numpy as np
from pilas_dataset import Dataset, StreamingPlan, lingbot_input, pi07_input


def verify_frames(episode, *, local=False):
    """用双机位灰度及轴值独立编码周期，识别串帧、轴序颠倒和未来观测。"""
    assert episode.length >= 3
    stamps = []
    previous = None
    for t in range(episode.length):
        frame = episode.frame(t)
        assert frame.instruction == "闭合夹爪"
        assert frame.timestamp == float(np.float32(t / 10))
        i = int(frame.state[0])
        assert 0 <= i < 10
        if previous is not None:
            assert i == (previous + 1) % 10
        previous = i
        assert abs(frame.images["observation.images.front"].mean() - (32 + 12 * i)) < 5
        assert abs(frame.images["observation.images.wrist"].mean() - (216 - 12 * i)) < 5
        if len(frame.state) == 12:
            np.testing.assert_equal(frame.state, [i, 2, 3, 4, 5, 90] + [3] * 6)
            np.testing.assert_equal(frame.action, [10 + i, 5, 4, 3, 2, 1])
        else:
            assert episode.length == 10 and i == t
            np.testing.assert_equal(frame.state, [i, 2, 3, 4, 5, 90])
            np.testing.assert_equal(frame.action, [1, 2, 3, 4, 5, 10 + i])
        if not local:
            times = frame.source_times_ns
            assert set(times) == {"front", "wrist", "joints", "target"}
            assert times["target"] == max(times.values())
            if stamps:
                assert all(times[key] > stamps[-1][key] for key in times)
            stamps.append(times)
    return stamps


def verify():
    """工作流只能新增标注，去重后窗口不得重复或跨示范。"""
    expected = None
    for key in ("PILAS_PLAN", "PILAS_WORKFLOW_PLAN", "PILAS_MERGED_PLAN"):
        plan = StreamingPlan(os.environ["PILAS_BASE_URL"], os.environ[key])
        (episode,) = plan.episodes()
        assert not list(plan.episodes("validation"))
        stamps = verify_frames(episode)
        if expected is None:
            expected = stamps
            assert not episode.annotations
        else:
            assert stamps == expected
        if key == "PILAS_WORKFLOW_PLAN":
            assert len(episode.annotations) == 1
            annotations = episode.annotations
        if key == "PILAS_MERGED_PLAN":
            extra, review = episode.label["supplements"]
            assert review["sample"]["annotations"][0]["id"] == "manual/actions"
            assert episode.timeline_source == "set-03"
            assert len(episode.segments) == 2
            assert plan.window_counts(use_subtasks=True) == {
                "available": episode.length - 3,
                "dropped": 3,
            }
            steps = list(plan.windows(use_subtasks=True, tail="pad"))
            assert len(steps) == episode.length
            assert [s.subtask for s in steps[:6]] == [
                "",
                "靠近方块",
                "靠近方块",
                "夹住方块",
                "夹住方块",
                "夹住方块",
            ]
            for i in (0, 2, episode.length - 1):
                assert steps[i].valid.tolist() == [True, False]
            assert pi07_input(steps[1])["prompt"] == "闭合夹爪\n靠近方块"
            if steps[1].state.shape[-1] == 6:
                assert lingbot_input(steps[3])["task"] == "闭合夹爪\n夹住方块"
                kit = Path(os.environ["HOME"]) / "kit"
                plan.examples(kit)
                subprocess.run(
                    [sys.executable, "pytorch.py", "--use-subtasks"],
                    cwd=kit,
                    check=True,
                )
            assert extra["sample"]["annotations"] == annotations
        states, actions, _ = episode.trajectory()
        windows = list(plan.windows(horizon=2, cameras=[]))
        assert len(windows) == episode.length - 1
        for t, sample in enumerate(windows):
            assert sample.frame == t and sample.valid.all()
            assert sample.instruction == "闭合夹爪"
            np.testing.assert_equal(sample.state[0], states[t])
            np.testing.assert_equal(sample.actions, actions[t : t + 2])
    root = plan.export_lerobot(Path(os.environ["HOME"]) / "export")
    with Dataset.open_lerobot(root / "train") as local:
        (item,) = local.episodes
        assert item.length == len(expected)
        assert item.label["supplements"] == episode.label["supplements"]
        assert item.annotations == episode.annotations
        assert verify_frames(item) == expected
        assert item.timeline_source == "set-03"
        batch = local.windows(horizon=2, cameras=[], use_subtasks=True, tail="pad")
        assert len(batch) == len(steps)
        for sample, online in zip(batch, steps, strict=True):
            assert sample.instruction == online.instruction
            np.testing.assert_equal(sample.valid, online.valid)
            np.testing.assert_equal(sample.actions, online.actions)
        if states.shape[1] == 6:
            info = item.recording.info
            assert info["features"]["action"]["pi_las_units"] == ["deg"] * 5 + [
                "percent"
            ]


if __name__ == "__main__":
    verify()
