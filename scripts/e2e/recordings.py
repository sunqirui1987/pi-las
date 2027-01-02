"""以七牛录制和已登记的资源编号为准，创建或复用双路 testdata 采集结果。"""

import base64
import hashlib
import io
import json
import subprocess
from pathlib import Path

import numpy as np
import pyarrow.parquet as pq
from pilas_dataset.language import read_tasks

from capture import CAPTURES, record, register, sample, upload
from gateway import require
from settings import login_fields, read_values
from workflows import EPISODES, collect, prepare, submit

DATASETS = "/internal/datasets/"


def trajectory_hash(states, actions, labels):
    """按六轴动作、反馈和逐帧任务固定示范身份，允许发布时重排任务编号。"""
    digest = hashlib.sha256()
    for array in (states, actions):
        require(
            array.shape == (len(labels), 6) and np.isfinite(array).all(),
            "七牛实录轨迹维度或数值无效",
        )
        digest.update(array.astype("<f4", copy=False).tobytes())
    digest.update(json.dumps(labels, ensure_ascii=False).encode())
    return digest.hexdigest()


def fingerprint(episode):
    """使用与原始轨迹相同的编码核对 SDK 发布数据。"""
    states, actions, tasks = episode.trajectory()
    return trajectory_hash(states, actions, [episode.recording.tasks[i] for i in tasks])


def full_recordings(files):
    """从云端原始 Parquet 计算对照摘要，不下载或复制完整视频。"""
    expected = []
    total = 0
    for name, contents in files.items():
        if not name.startswith("episodes/") or "/data/" not in name:
            continue
        root = name.split("/data/")[0]
        tasks = pq.read_table(io.BytesIO(files[root + "/meta/tasks.parquet"]))
        names = read_tasks(tasks, len(tasks))
        frames = pq.read_table(io.BytesIO(contents))
        ids = frames["episode_index"].to_numpy()
        require(set(ids) == set(range(8)), "完整录制的示范编号不符")
        for i in range(8):
            rows = frames.filter(ids == i)
            require(
                rows["frame_index"].to_pylist() == list(range(len(rows))),
                "实录帧号不连续",
            )
            expected.append(
                trajectory_hash(
                    np.asarray(rows["observation.state"].to_pylist()),
                    np.asarray(rows["action"].to_pylist()),
                    [names[k] for k in rows["task_index"].to_pylist()],
                )
            )
        total += len(frames)
    require(len(expected) == 32 and total == 11938, "七牛实录数量不完整")
    return expected


def cloud_inputs(installed, *, testdata):
    """使用本次核验的真实登记编号，只通过管道接收七牛回放所需数据。"""
    values = read_values(Path(".env"))
    credentials = login_fields(values)
    selector = dict(credentials)
    if "QINIU_RECORDING_BUCKET" in values or "QINIU_RECORDING_PREFIX" in values:
        bucket = values.get("QINIU_RECORDING_BUCKET")
        prefix = values.get("QINIU_RECORDING_PREFIX")
        require(bucket and prefix, "请补全七牛录制空间和目录")
        selector.update(bucket=bucket, prefix=prefix.rstrip("/") + "/")
    command = ["go", "run", "./api/cmd/load-test-data"]
    if installed:
        command = [
            "docker",
            "compose",
            "run",
            "--rm",
            "--no-deps",
            "-T",
            "api",
            "load-test-data",
            "-config",
            "/config/config.yaml",
        ]
    elif testdata:
        command.append("-local-release")
    result = subprocess.run(
        command,
        input=json.dumps(selector).encode(),
        stdout=subprocess.PIPE,
        check=True,
    )
    data = json.loads(result.stdout)
    items = data["bindings"]
    require(
        len(items) == len(EPISODES) == len({x["workflow_id"] for x in items}),
        "工作流登记不完整",
    )
    datasets = {x["dataset_id"] for x in items}
    for item in items:
        datasets.update(item["inputs"].values())
    require(len(datasets) == 8, "未覆盖全部八个样例数据集")
    files = {k: base64.b64decode(v, validate=True) for k, v in data["files"].items()}
    device, ros = (sample(files, key) for key in data["clips"])
    return credentials, items, (device, ros), full_recordings(files)


def sealed(api, captures, namespace, kind, report):
    """核对个人录制的协议、四路专用话题和封存回执，已封存但未登记时只补登记。"""
    name = namespace + "-" + kind
    matches = [
        row for row in captures if row["name"] == name and row["state"] == "SEALED"
    ]
    if not matches:
        return None
    require(len(matches) == 1, "存在重复的同批录制，请核对采集记录")
    row = matches[0]
    require(
        row["managed"] == (kind == "ros") and row["parts"] >= 4 and row["bytes"] > 0,
        "录制类型或封存内容不符",
    )
    dataset = row.get("dataset_id")
    if not dataset:
        return register(api, row["id"], name, report)
    item = api.call(DATASETS + dataset)
    require(
        item["source"] == "CAPTURE"
        and item["format"] == "LEROBOT_V3"
        and item["episodes"] == 1,
        "采集登记已变化",
    )
    report("复用封存采集", capture=row["id"], dataset=dataset)
    return dataset


def prepare_captures(api, bindings, clips, report):
    """按七牛原始登记编号隔离回放，复用真实录制和同修订的零算子追加结果。"""
    identity = json.dumps([bindings[0]["dataset_id"], bindings[2]["dataset_id"]])
    namespace = "testdata_" + hashlib.sha256(identity.encode()).hexdigest()[:12]
    captures = api.call(CAPTURES)
    device = sealed(api, captures, namespace, "api", report)
    ros = sealed(api, captures, namespace, "ros", report)
    binding = bindings[8]
    path = "/internal/workflows/" + binding["workflow_id"] + "/runs"
    existing = [
        item
        for item in api.call("/internal/datasets?q=testdata")["items"]
        if item["name"].casefold() == "testdata"
    ]
    require(len(existing) <= 1, "testdata 登记有歧义")
    if existing:
        require(device and ros, "已有 testdata 不是本次两路录制，未覆盖")
    if not device:
        report("设备 API 分片上传")
        with api.capture_token(namespace + "-capture") as token:
            device = upload(api, token, namespace, clips[0], report)
    if not ros:
        report("ROS 2 DDS 实录回放")
        ros = record(api, namespace, clips[1], report)
    inputs = {"d3": ros}
    jobs = [
        row
        for row in api.call(path)["items"]
        if row["input_dataset_id"] == device
        and row.get("inputs") == inputs
        and row["revision"] == binding["revision"]
        and not row.get("result_dataset_deleted")
        and row["status"] in ("PENDING", "RUNNING", "COMPLETED")
    ]
    if existing:
        item = existing[0]
        require(
            item.get("is_result")
            and item["episodes"] == 2
            and any(row.get("result_dataset_id") == item["dataset_id"] for row in jobs),
            "同名数据集不属于本次采集合并，未覆盖",
        )
        report("复用 testdata", dataset=item["dataset_id"], episodes=2)
        return item["dataset_id"]
    plan = prepare(api, dict(binding, dataset_id=device, inputs=inputs), 2, 0)
    require(plan[2]["expanded_steps"] == 0, "采集合并不得运行算子")
    run_id = jobs[0]["run_id"] if jobs else submit(api, plan, report)
    result = collect(api, plan, run_id, report)
    api.call(DATASETS + result, dict(name="testdata", display_name=""), method="PATCH")
    saved = api.call(DATASETS + result)
    require(
        saved["name"] == "testdata" and saved["episodes"] == 2, "testdata 登记不完整"
    )
    report("testdata 已登记", dataset=result, episodes=2)
    return result
