"""回放公开 SO-101 单集实录，通过设备分片接口和独立 DDS 话题分别采集。"""

import base64
import hashlib
import io
import json
import subprocess
from pathlib import Path

import av
import numpy as np
import pyarrow.parquet as pq

from gateway import poll, require

CAPTURES = "/internal/captures"
IMAGE = "ros:jazzy-ros-core"
CAMERAS = ("front", "wrist")


def sample(files, root):
    """读取单集实录的真实反馈和指令，按相同帧号重编码双机位画面。"""
    info = json.loads(files[root + "meta/info.json"])
    features = info["features"]
    names = features["action"]["names"]
    require(
        names == features["observation.state"]["names"] and len(names) == 6,
        "实录轴定义不匹配",
    )
    metadata = io.BytesIO(files[root + "meta/episodes/chunk-000/file-000.parquet"])
    (episode,) = pq.read_table(metadata).to_pylist()
    table = pq.read_table(io.BytesIO(files[root + "data/chunk-000/file-000.parquet"]))
    count = len(table)
    require(
        info["fps"] == 30 and count == episode["length"] == 240,
        "预期为 30 Hz 的 8 秒单集",
    )
    require(table["frame_index"].to_pylist() == list(range(count)), "实录帧号不连续")
    rows = []
    for state, target in zip(
        table["observation.state"].to_pylist(), table["action"].to_pylist(), strict=True
    ):
        require(np.isfinite([state, target]).all(), "实录存在非有限值")
        rows.append(dict(joints=state, target=target))
    for key, width in zip(CAMERAS, (320, 240), strict=True):
        path = root + f"videos/observation.images.{key}/chunk-000/file-000.mp4"
        with av.open(io.BytesIO(files[path])) as video:
            for i, (frame, row) in enumerate(
                zip(video.decode(video=0), rows, strict=True)
            ):
                require(
                    abs(float(frame.time) - i / 30) < 0.001, "机位帧时间与轨迹不一致"
                )
                jpeg = io.BytesIO()
                frame.to_image().resize((width, 180)).save(
                    jpeg, format="JPEG", quality=85
                )
                row[key] = base64.b64encode(jpeg.getvalue()).decode()
    return dict(
        task=episode["tasks"][0],
        names=[n.removesuffix(".pos") for n in names],
        rows=rows,
    )


def docker_replay(data, mode, domain=0, *, installed=False):
    """只向容器传入公开录制。开发环境单独启动 Jazzy，部署环境使用实例内的 ROS 域。"""
    command = [
        "docker",
        "run",
        "--rm",
        "--pull=never",
        "-i",
        "--network",
        "none" if mode == "cdr" else "host",
        "--cap-drop",
        "ALL",
        "--security-opt",
        "no-new-privileges",
        "--user",
        "65534:65534",
        "--read-only",
        "--tmpfs",
        "/tmp:rw,nosuid,size=64m",
        "-e",
        "HOME=/tmp",
        "-e",
        f"ROS_DOMAIN_ID={domain}",
        "-e",
        "FASTDDS_BUILTIN_TRANSPORTS=UDPv4",
        IMAGE,
        "python3",
        "-c",
        Path(__file__).with_name("publisher.py").read_text(),
        mode,
    ]
    if installed:
        # 直接使用本实例的 Jazzy 和网络命名空间，不在宿主机暴露 DDS。
        command = [
            "docker",
            "compose",
            "exec",
            "-T",
            "-e",
            f"ROS_DOMAIN_ID={domain}",
            "api",
            "/ros_entrypoint.sh",
            "python3",
            "/opt/pi-las-demo/scripts/e2e/publisher.py",
            mode,
        ]
    result = subprocess.run(
        command,
        input=json.dumps(data, allow_nan=False).encode(),
        capture_output=True,
        timeout=60,
    )
    require(
        result.returncode == 0,
        "ROS 容器失败，请检查 Jazzy 镜像、Docker 主机网络及四路订阅",
    )
    return result.stdout


def topics(namespace):
    """同一现场时钟的双机位、关节反馈与目标指令。"""
    return [
        dict(
            key=key,
            topic=f"/{namespace}/{key}",
            action=key == "target",
            hz=30,
            message_type="sensor_msgs/msg/"
            + ("CompressedImage" if key in CAMERAS else "JointState"),
        )
        for key in (*CAMERAS, "joints", "target")
    ]


def upload(api, token, namespace, data, report):
    """真实设备 begin、分片、finish 和状态回读，分片边界为左闭右开纳秒。"""
    rows = [
        json.loads(line)
        for line in docker_replay(data, "cdr", installed=api.installed).splitlines()
    ]
    require(len(rows) == len(data["rows"]), "CDR 序列化帧数不一致")
    name = namespace + "-api"
    rid = api.call(CAPTURES, dict(name=name, api_key_id=token["id"]))["id"]
    report("设备接收", capture=rid)

    def send(op, **fields):
        """用本轮临时凭证访问指定录制。"""
        return api.call(
            "/v1/captures/" + rid,
            dict(op=op, capture_id=rid, **fields),
            secret=token["secret"],
        )

    streams = topics(namespace)
    for stream in streams:
        stream.update(
            kind="action" if stream.pop("action") else "ros2",
            encoding="cdr",
            required=True,
        )
    send(
        "begin",
        streams=streams,
        device="so_follower",
        robot_type="so_follower",
        clock="control_cycle",
        task=data["task"],
    )
    totals = []
    for stream in streams:
        key = stream["key"]
        chunks = range(0, len(rows), 30)
        for seq, start in enumerate(chunks):
            batch = [r[key] for r in rows[start : start + 30]]
            lines = "".join(json.dumps(r) + "\n" for r in batch)
            digest = hashlib.sha256(lines.encode()).hexdigest()
            receipt = send(
                "part",
                key=key,
                seq=seq,
                start_ns=batch[0]["t_ns"],
                end_ns=str(int(batch[-1]["t_ns"]) + 1),
                samples=len(batch),
                jsonl=lines,
                sha256=digest,
            )
            require(
                receipt["key"] == key
                and receipt["seq"] == seq
                and receipt["sha256"] == digest,
                "设备分片回执与提交内容不一致",
            )
        totals.append(dict(key=key, parts=len(chunks), samples=len(rows)))
    finished = send(
        "finish",
        duration_ns=str(len(rows) * 1_000_000_000 // 30),
        gaps=[],
        streams=totals,
    )
    status = send("status")
    require(finished["state"] == status["state"] == "SEALED", "设备录制未封存")
    progress = {s["key"]: s for s in status["streams"]}
    for expected in totals:
        actual = progress[expected["key"]]
        require(
            actual["confirmed_ranges"] == [[0, expected["parts"]]]
            and actual["samples"] == expected["samples"],
            "设备分片未全部确认",
        )
    return register(api, rid, name, report)


def register(api, rid, name, report):
    """登记原件并检查工作台能否读取单条 LeRobot V3 示范。"""
    dataset = api.call(f"{CAPTURES}/{rid}/register", dict(name=name))["dataset_id"]
    item = api.call("/internal/datasets/" + dataset)
    require(
        item["format"] == "LEROBOT_V3"
        and item["episodes"] == 1
        and item["source"] == "CAPTURE",
        "采集登记异常",
    )
    report("采集登记", capture=rid, dataset=dataset)
    return dataset


def record(api, namespace, data, report):
    """用实际 DDS 发布器驱动网关，异常也限时停止接收。"""
    domain = api.call(CAPTURES + "/ros2")["domain_id"]
    name = namespace + "-ros"
    rid = api.call(
        CAPTURES + "/ros2",
        dict(
            name=name,
            task=data["task"],
            device="so_follower",
            robot_type="so_follower",
            seconds=75,
            streams=topics(namespace),
        ),
    )["id"]
    report("ROS 2 接收", capture=rid)

    def current():
        """仅查找本次发起的录制。"""
        return next(item for item in api.call(CAPTURES) if item["id"] == rid)

    poll(current, "state", {"STARTING", "LAUNCHING"}, "RECEIVING", 40)
    try:
        docker_replay(data, namespace, domain, installed=api.installed)
    finally:
        if current()["state"] == "RECEIVING":
            api.call(f"{CAPTURES}/{rid}/receiver", {"action": "stop"})
    result = poll(current, "state", {"RECEIVING", "STOPPING"}, "SEALED", 180)
    require(result["parts"] >= 4 and result["bytes"] > 0, "ROS 2 接收为空")
    return register(api, rid, name, report)
