"""上传一条已同步的 SO-101 示范。输入按控制周期排列，不发送机器人指令。"""

import hashlib
import json
import math
import os
import re
import sys
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

AXES = [
    "shoulder_pan",
    "shoulder_lift",
    "elbow_flex",
    "wrist_flex",
    "wrist_roll",
    "gripper",
]
KEYS = ("front", "wrist", "joints", "target")


class NoRedirect(HTTPRedirectHandler):
    """拒绝向其他地址转交设备凭证。"""

    def redirect_request(self, *args):
        """仅允许原始请求。"""
        return None


def declaration(hz):
    """两路压缩图像使用完整 CDR。五轴角度为度，夹爪为从闭到开的百分比。"""
    fields = [
        dict(name=axis, unit="percent" if axis == "gripper" else "deg", dtype="float32")
        for axis in AXES
    ]
    streams = []
    for key in KEYS:
        item = dict(key=key, required=True, hz=hz)
        if key in ("front", "wrist"):
            item.update(
                kind="ros2",
                encoding="cdr",
                topic="/" + key,
                message_type="sensor_msgs/msg/CompressedImage",
            )
        else:
            item.update(
                kind="action" if key == "target" else "state",
                encoding="jsonl",
                fields=fields,
            )
        streams.append(item)
    return streams


def upload(rows, task, hz):
    """每个周期每路一片，适用于短示范。同一录制重试须使用完全相同的输入。"""
    base = os.environ["PILAS_BASE_URL"].rstrip("/")
    site = urlsplit(base)
    local = site.scheme == "http" and site.hostname in ("localhost", "127.0.0.1", "::1")
    if (
        (site.scheme != "https" and not local)
        or not site.hostname
        or site.username is not None
        or site.path
        or site.query
        or site.fragment
    ):
        raise ValueError("请使用工作台 HTTPS 根地址")
    recording = os.environ["PILAS_RECORDING_ID"]
    if not re.fullmatch(r"rec_[a-z0-9_]+", recording) or not 1 <= hz <= 1000:
        raise ValueError("请检查录制编号和频率")
    opener = build_opener(NoRedirect)

    def send(op, **fields):
        """用录制、操作和分片序号固定幂等键，失败时不打印正文或凭证。"""
        identity = f"{recording}-{op}-{fields.get('key', '')}-{fields.get('seq', '')}"
        payload = dict(op=op, capture_id=recording, **fields)
        request = Request(
            base + "/v1/captures/" + recording,
            data=json.dumps(payload, allow_nan=False).encode(),
            headers={
                "Authorization": "Bearer " + os.environ["PILAS_API_KEY"],
                "Content-Type": "application/json",
                "Idempotency-Key": identity,
            },
        )
        with opener.open(request, timeout=150) as response:
            return json.load(response)

    send(
        "begin",
        device="so101_follower",
        robot_type="so101_follower",
        task=task,
        clock="control_cycle",
        streams=declaration(hz),
    )
    last = -1
    count = 0
    for line in rows:
        frame = json.loads(line)
        t = int(frame["t_ns"])
        if t <= last or count >= 1024:
            raise ValueError("相对时间必须递增，单次示例最多 1024 帧")
        last = t
        for key in KEYS:
            row = {"t_ns": str(t)}
            if key in ("front", "wrist"):
                row["cdr_base64"] = frame[key]
            else:
                values = frame[key]
                if len(values) != len(AXES) or not all(
                    math.isfinite(x) for x in values
                ):
                    raise ValueError("需要六维实测位置和六维控制目标")
                row["values"] = values
            text = json.dumps(row, allow_nan=False) + "\n"
            send(
                "part",
                key=key,
                seq=count,
                start_ns=str(t),
                end_ns=str(t + 1),
                samples=1,
                jsonl=text,
                sha256=hashlib.sha256(text.encode()).hexdigest(),
            )
        count += 1
    if count == 0:
        raise ValueError("请提供一条完整示范")
    return send(
        "finish",
        duration_ns=str(last + 1_000_000_000 // hz),
        gaps=[],
        streams=[dict(key=k, parts=count, samples=count) for k in KEYS],
    )


if __name__ == "__main__":
    try:
        result = upload(sys.stdin, sys.argv[1], int(sys.argv[2]))
    except Exception:
        raise SystemExit("上传失败，请核对录制进度、输入格式与授权。") from None
    print(result["state"])
