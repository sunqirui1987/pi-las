"""按同一示范、同一任务的连续时段索引窗口，禁止目标穿越任务边界。"""

from bisect import bisect_right
from dataclasses import dataclass

import numpy as np


@dataclass(frozen=True)
class Sample:
    """动作形状为未来步数乘轴数，valid 为有效步掩码，图像和状态只含历史。"""

    images: dict
    instruction: str
    state: np.ndarray
    actions: np.ndarray
    valid: np.ndarray
    dataset_id: str | None
    episode: int
    frame: int
    task: str = ""
    subtask: str = ""


def _boundaries(episode, tasks, use_subtasks):
    """按帧时刻切分总任务与有指令的子任务。描述、空指令和未覆盖区间不额外切段。"""
    ends = set((np.flatnonzero(tasks[1:] != tasks[:-1]) + 1).tolist())
    ends.add(len(tasks))
    if use_subtasks and episode.segments:
        times = np.arange(episode.length) / episode.recording.fps
        for segment in episode.segments:
            if not segment.get("subtask", "").strip():
                continue
            left, right = np.searchsorted(times, [segment["start"], segment["end"]])
            if left < right:
                ends.update((int(left), int(right)))
    return sorted(ends - {0})


class Windows:
    """按帧步长采样。history 含当前帧，horizon 从当前帧开始，tail 取 drop 或 pad。"""

    def __init__(
        self,
        episodes,
        *,
        cameras=None,
        history=1,
        horizon=16,
        stride=1,
        tail="drop",
        use_subtasks=False,
    ):
        """索引只保存每段的边界和累计数量，初始化不加载视频。"""
        if any(
            type(n) is not int or n <= 0 for n in (history, horizon, stride)
        ) or tail not in ("drop", "pad"):
            raise ValueError("窗口参数必须为正整数，尾部策略为 drop 或 pad")
        if type(use_subtasks) is not bool:
            raise ValueError("use_subtasks 必须是布尔值")
        self.use_subtasks = use_subtasks
        self.dropped = 0
        self.history = history
        self.horizon = horizon
        self.stride = stride
        self.cameras = cameras
        self.ends = []
        self.spans = []
        total = 0
        for episode in episodes:
            states, actions, tasks = episode.trajectory()
            if states is None or actions is None:
                raise ValueError("缺少 observation.state 或 action，不能生成动作窗口")
            start = 0
            for end in _boundaries(episode, tasks, use_subtasks):
                first = start + history - 1
                stop = int(end) if tail == "pad" else int(end) - horizon + 1
                self.dropped += len(range(first, end, stride)) - len(
                    range(first, stop, stride)
                )
                if first < stop:
                    total += len(range(first, stop, stride))
                    self.ends.append(total)
                    self.spans.append((episode, first, int(end)))
                start = int(end)

    def __len__(self):
        """返回有效锚点数，空集合为零。"""
        return self.ends[-1] if self.ends else 0

    def __getitem__(self, index):
        """从左侧历史取观测，从锚点向右取监督。补齐值只占位，训练时必须屏蔽。"""
        if not 0 <= index < len(self):
            raise IndexError("样本编号越界")
        i = bisect_right(self.ends, index)
        episode, first, end = self.spans[i]
        t = first + (index - (self.ends[i - 1] if i else 0)) * self.stride
        start = t + 1 - self.history
        frames = [episode.frame(k, self.cameras) for k in range(start, t + 1)]
        images = {
            key: np.stack([f.images[key] for f in frames]) for key in frames[0].images
        }
        states, actions, _ = episode.trajectory()
        count = min(self.horizon, end - t)
        chunk = np.zeros((self.horizon, actions.shape[1]), dtype=np.float32)
        chunk[:count] = actions[t : t + count]
        task = frames[-1].instruction
        subtask = ""
        if self.use_subtasks and frames[-1].segment:
            subtask = frames[-1].segment.get("subtask", "").strip()
        instruction = f"{task}\n{subtask}" if subtask else task
        return Sample(
            images,
            instruction,
            states[start : t + 1].copy(),
            chunk,
            np.arange(self.horizon) < count,
            episode.dataset.dataset_id,
            episode.position,
            t,
            task,
            subtask,
        )


def collate_samples(samples):
    """为 PyTorch DataLoader 逐机位组批，保留语言、来源和有效步掩码。"""
    from torch.utils.data import default_collate

    if not samples or any(s.images.keys() != samples[0].images.keys() for s in samples):
        raise ValueError("空批次或机位集合不一致")
    return default_collate(
        [dict(vars(s), dataset_id=s.dataset_id or "") for s in samples]
    )
