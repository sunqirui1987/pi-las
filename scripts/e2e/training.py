"""冻结工作流结果，按客户协议重新读取，检查语言与轨迹，并在 CPU 上更新官方 ACT 权重。"""

import json
import math
from collections import Counter
from importlib.metadata import version
from itertools import batched, chain

import numpy as np
import torch
from lerobot.configs.types import FeatureType, PolicyFeature
from lerobot.datasets.lerobot_dataset import LeRobotDataset
from lerobot.policies.act.configuration_act import ACTConfig
from lerobot.policies.act.modeling_act import ACTPolicy
from pilas_dataset import Dataset, StreamingPlan, Windows, lingbot_input, pi07_input

from gateway import require
from recordings import fingerprint

TRAINING = "/internal/training"
CAMERAS = ("observation.images.front", "observation.images.wrist")
HORIZON = 16


def publish(api, token, name, ids, count, report, directory):
    """按修订发布后只通过新版本编号和临时授权读取训练数据。"""
    request = dict(
        name=name,
        dataset_ids=ids,
        template="python",
        horizon=HORIZON,
        validation_percent=25,
        merge=False,
    )
    view = api.call(TRAINING + "/preview", request)
    require(
        not view["issues"] and not view.get("overlaps"), "训练预检存在问题或重复示范"
    )
    require(
        all(not s.get("export_issues") and s["is_result"] for s in view["sources"]),
        "结果存在导出问题",
    )
    quality = view["quality"]
    require(
        all(quality[k] == count for k in ("total", "camera", "state", "action")),
        "训练示范或相机、状态、动作缺失",
    )
    result = api.call(TRAINING + "/plans", dict(request, revision=view["revision"]))
    pid = result["plan_id"]
    report(
        "训练发布",
        plan=pid,
        episodes=count,
        frames=quality["frames"],
        subtask_frames=quality["subtask_frames"],
    )
    api.call(f"{TRAINING}/plans/{pid}/key", dict(api_key_id=token["id"]))
    plan = StreamingPlan(
        api.url, pid, api_key=token["secret"], cache=directory / "cache"
    )
    require(
        [s["dataset_id"] for s in plan.manifest["sources"]] == ids
        and plan.manifest["revision"] == view["revision"],
        "取数版本与预检不一致",
    )
    return plan


def check_capture(episode, original, exact):
    """逐帧比对真实目标指令和反馈。DDS 的接收时间重采样允许跳帧，不允许乱序或虚构指令。"""
    states, actions, _ = episode.trajectory()
    source = np.array([r["target"] for r in original["rows"]], dtype=np.float32)
    feedback = np.array([r["joints"] for r in original["rows"]], dtype=np.float32)
    if exact:
        require(
            np.array_equal(actions, source) and np.array_equal(states, feedback),
            "设备上传前后轨迹不一致",
        )
    else:
        require(
            0.95 * len(source) <= len(actions) <= len(source), "DDS 保留的指令不足 95%"
        )
        pos = 0
        for state, action in zip(states, actions, strict=True):
            while pos < len(source) and not np.array_equal(source[pos], action):
                pos += 1
            require(pos < len(source), "DDS 指令乱序或轴值变化")
            require(
                any(
                    np.array_equal(x, state)
                    for x in feedback[max(0, pos - 2) : pos + 1]
                ),
                "DDS 反馈错位",
            )
            pos += 1
    for t in (0, episode.length // 2, episode.length - 1):
        frame = episode.frame(t)
        times = frame.source_times_ns
        require(
            frame.instruction == original["task"] and set(frame.images) == set(CAMERAS),
            "采集任务或双机位不符",
        )
        require(
            times
            and set(times) == {"front", "wrist", "joints", "target"}
            and max(times.values()) == times["target"],
            "源时钟不完整或观测晚于指令",
        )


def check_language(episode):
    """在全部帧核对子任务开关，在一条有指令的窗口检查双机位适配器。"""
    require(
        episode.segments
        and all(s.get("subtask", "").strip() for s in episode.segments),
        "动作时序算子未逐段输出子任务",
    )
    kwargs = dict(cameras=[], tail="pad", horizon=HORIZON)
    plain = Windows([episode], **kwargs)
    tagged = Windows([episode], use_subtasks=True, **kwargs)
    active = 0
    for i in range(episode.length):
        item = tagged[i]
        require(
            plain[i].instruction == item.task and not plain[i].subtask,
            "关闭子任务后总任务改变",
        )
        if not item.subtask:
            require(item.instruction == item.task, "空白区间未使用总任务")
            continue
        require(
            item.instruction == item.task + "\n" + item.subtask,
            "子任务指令未进入训练窗口",
        )
        if active == 0:
            window = Windows([episode], tail="pad", use_subtasks=True, horizon=HORIZON)[
                i
            ]
            require(
                pi07_input(window)["prompt"]
                == lingbot_input(window)["task"]
                == item.instruction,
                "语言适配器不一致",
            )
        active += 1
    require(active > 0, "没有有效子任务帧")
    return active


def episode_contents(episode):
    """形状、轴序、任务文本与主轨在重排示范和任务编号后仍应一致。"""
    axes = tuple(
        tuple(episode.recording.info["features"][key].get("names") or [])
        for key in ("observation.state", "action")
    )
    timeline = tuple(
        (s["start"], s["end"], s.get("subtask") or "") for s in episode.segments
    )
    return fingerprint(episode), axes, timeline


def check_plan(plan, count, *, originals=None, language=False, expected=None):
    """从两个分区逐条加载真实轨迹并解码图像，禁止只读统计就判定成功。"""
    actual = Counter()
    seen = 0
    active = 0
    frames = 0
    splits = {split: Counter() for split in ("train", "validation")}
    captures = {
        original["task"]: (i, original) for i, original in enumerate(originals or ())
    }
    for split in ("train", "validation"):
        before = seen
        for episode in plan.episodes(split):
            state, action, _ = episode.trajectory()
            for values in (state, action):
                require(
                    values.shape == (episode.length, 6) and np.isfinite(values).all(),
                    "轨迹维度或数值异常",
                )
            frame = episode.frame(episode.length // 2)
            require(
                set(frame.images) == set(CAMERAS) and frame.instruction.strip(),
                "图像或任务缺失",
            )
            contents = episode_contents(episode)
            splits[split][contents] += 1
            actual[contents[0]] += 1
            if originals is not None:
                require(frame.instruction in captures, "采集任务重复或不属于本次回放")
                index, original = captures.pop(frame.instruction)
                check_capture(episode, original, index == 0)
            if language:
                active += check_language(episode)
            seen += 1
            frames += episode.length
        require(seen > before, "缺少独立训练或验证示范")
    require(
        seen == count and frames == plan.manifest["quality"]["frames"],
        "发布前后示范数或帧数不同",
    )
    if expected is not None:
        require(actual == Counter(expected), "全量回读有缺失、重复或改写的示范")
    if language:
        require(
            active == plan.manifest["quality"]["subtask_frames"],
            "子任务覆盖统计与实际训练语言不符",
        )
    return frames, splits


def check_export(groups, splits):
    """逐示范对照 SDK 发布和本地导出的训练及验证内容。"""
    for split, expected in splits.items():
        actual = Counter()
        for group in groups:
            with Dataset.open_lerobot(group / split) as dataset:
                actual.update(episode_contents(episode) for episode in dataset.episodes)
        require(
            actual == expected, f"{split} 导出的轨迹、任务、子任务或轴序与发布版本不符"
        )


def train_act(root):
    """官方加载器分别打开导出分区，只使用训练集统计，验证参数确实改变。"""
    torch.set_num_threads(3)
    torch.manual_seed(16)
    stats = json.loads((root / "train/meta/stats.json").read_bytes())

    def batches(split):
        """按单条示范切连续动作块，尾块使用官方掩码，覆盖全部帧且不跨示范。"""
        data = LeRobotDataset(
            "local/e2e-" + split,
            root=root / split,
            video_backend="pyav",
            delta_timestamps={"action": [i / 30 for i in range(HORIZON)]},
        )
        offset = 0
        indices = []
        for row in data.meta.episodes:
            end = int(row["dataset_to_index"])
            require(int(row["dataset_from_index"]) == offset < end, "导出示范不连续")
            indices.extend(range(offset, end, HORIZON))
            offset = end
        require(offset == len(data) > 0, "导出分区帧数不符")
        for group in batched(indices, 8):
            rows = [data[i] for i in group]
            values = {
                k: torch.stack([r[k] for r in rows])
                for k in (*CAMERAS, "observation.state", "action", "action_is_pad")
            }
            for key in ("observation.state", "action"):
                mean = torch.tensor(stats[key]["mean"])
                std = torch.tensor(stats[key]["std"]).clamp_min(1e-6)
                values[key] = (values[key] - mean) / std
            # 仅对模型输入统一双机位尺寸，导出文件保留原始分辨率。
            for key in CAMERAS:
                image = torch.nn.functional.interpolate(
                    values[key], size=(120, 160), mode="bilinear", align_corners=False
                )
                values[key] = (image - 0.5) / 0.5
            require(all(r["task"].strip() for r in rows), "官方加载器未读取任务")
            yield values

    batches_train = batches("train")
    train = next(batches_train)
    features = {
        k: PolicyFeature(type=FeatureType.VISUAL, shape=tuple(train[k].shape[1:]))
        for k in CAMERAS
    }
    features["observation.state"] = PolicyFeature(type=FeatureType.STATE, shape=(6,))
    config = ACTConfig(
        input_features=features,
        output_features={"action": PolicyFeature(type=FeatureType.ACTION, shape=(6,))},
        device="cpu",
        push_to_hub=False,
        chunk_size=HORIZON,
        n_action_steps=HORIZON,
        pretrained_backbone_weights=None,
        dim_model=64,
        n_heads=4,
        n_encoder_layers=1,
        n_decoder_layers=1,
        dim_feedforward=128,
        use_vae=False,
    )
    model = ACTPolicy(config)
    model.train()
    optimizer = torch.optim.AdamW(model.parameters(), lr=1e-4, weight_decay=0)
    losses = []
    delta = 0.0
    train_frames = 0
    for batch in chain((train,), batches_train):
        optimizer.zero_grad(set_to_none=True)
        loss, _ = model(batch)
        require(torch.isfinite(loss), "训练损失无效")
        loss.backward()
        params = [p for p in model.parameters() if p.grad is not None]
        require(
            params and all(torch.isfinite(p.grad).all() for p in params), "梯度无效"
        )
        parameter = max(params, key=lambda p: p.grad.abs().max().item())
        before = parameter.detach().clone()
        optimizer.step()
        change = (parameter.detach() - before).abs().max().item()
        require(math.isfinite(change) and change > 0, "训练后参数没有有效变化")
        delta = max(delta, change)
        losses.append(loss.item())
        train_frames += int((~batch["action_is_pad"]).sum())
    model.eval()
    validation = []
    valid_frames = 0
    with torch.no_grad():
        for batch in batches("validation"):
            holdout, _ = model(batch)
            require(torch.isfinite(holdout), "独立验证损失无效")
            validation.append(holdout.item())
            valid_frames += int((~batch["action_is_pad"]).sum())
    require(train_frames and valid_frames, "缺少训练或验证动作")
    return dict(
        lerobot=version("lerobot"),
        steps=len(losses),
        train_frames=train_frames,
        validation_frames=valid_frames,
        loss=sum(losses) / len(losses),
        validation_loss=sum(validation) / len(validation),
        weight_delta=delta,
    )
