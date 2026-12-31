"""只从网关管道接收订阅计划，标准输出仅传输原始 ROS 2 事件。"""

import base64
import hashlib
import json
import select
import sys
import time
from datetime import datetime, timezone

import rclpy
from rclpy.qos import qos_profile_sensor_data
from rclpy.signals import SignalHandlerOptions
from rosidl_runtime_py.utilities import get_message


def emit(capture_id, **event):
    """管道背压传递给订阅线程，禁止在内存中无限积压。"""
    print(json.dumps(dict(capture_id=capture_id, **event)), flush=True)


class Channel:
    """每路独立编号，按接收单调时钟切片，保留消息头及完整 CDR。"""

    def __init__(self, capture_id, key, start):
        """记录本路累计样本数与尚未封片的接收区间。"""
        self.capture_id = capture_id
        self.key = key
        self.start = start
        self.rows = []
        self.size = self.seq = self.count = 0
        self.first = self.last = 0

    def receive(self, data):
        """原始订阅回调不调用 HTTP，单个样本不能超过单片限制。"""
        t = max(self.last + 1, time.monotonic_ns() - self.start)
        row = (
            json.dumps({"t_ns": str(t), "cdr_base64": base64.b64encode(data).decode()})
            + "\n"
        )
        if len(row) > 8 << 20:
            raise SystemExit(4)
        if self.rows and (
            len(self.rows) >= 100000
            or t - self.first >= 1_000_000_000
            or self.size + len(row) > 8 << 20
        ):
            self.flush()
        if not self.rows:
            self.first = t
        self.last = t
        self.rows.append(row)
        self.size += len(row)
        self.count += 1

    def flush(self):
        """按相对纳秒和实际行数保存非空分片。"""
        if not self.rows:
            return
        text = "".join(self.rows)
        emit(
            self.capture_id,
            op="part",
            key=self.key,
            seq=self.seq,
            start_ns=str(self.first),
            end_ns=str(self.last + 1),
            samples=len(self.rows),
            sha256=hashlib.sha256(text.encode()).hexdigest(),
            jsonl=text,
        )
        self.rows.clear()
        self.size = 0
        self.seq += 1


def collect(node, channels, start, seconds):
    """只监听外部话题，收到网关停止请求或达到时间上限后结束。"""
    while time.monotonic_ns() - start < seconds * 1_000_000_000:
        if select.select([sys.stdin], [], [], 0)[0]:
            break
        rclpy.spin_once(node, timeout_sec=0.1)
        for channel in channels:
            age = time.monotonic_ns() - start - channel.first
            if channel.rows and age >= 1_000_000_000:
                channel.flush()


def record(node, plan):
    """订阅完成后通知网关，停止或到期时排空各路缓存。"""
    seconds = plan.pop("seconds")
    capture_id = plan.pop("capture_id")
    channels = []
    for stream in plan["streams"]:
        channel = Channel(capture_id, stream["key"], 0)
        channels.append(channel)
        node.create_subscription(
            get_message(stream["message_type"]),
            stream["topic"],
            channel.receive,
            qos_profile_sensor_data,
            raw=True,
        )
    start = time.monotonic_ns()
    for channel in channels:
        channel.start = start
    emit(capture_id, recorded_at=datetime.now(timezone.utc).isoformat(), **plan)
    collect(node, channels, start, seconds)
    for channel in channels:
        channel.flush()
    if not all(channel.count for channel in channels):
        raise SystemExit(3)
    emit(
        capture_id,
        op="finish",
        duration_ns=str(time.monotonic_ns() - start),
        streams=[dict(key=c.key, parts=c.seq, samples=c.count) for c in channels],
        gaps=[],
    )


def main():
    """管道关闭即退出，不开启参数服务或发布控制消息。"""
    plan = json.loads(sys.stdin.readline())
    rclpy.init(args=[], signal_handler_options=SignalHandlerOptions.NO)
    node = rclpy.create_node(
        "pilas_" + plan["capture_id"],
        enable_rosout=False,
        start_parameter_services=False,
    )
    try:
        record(node, plan)
    finally:
        node.destroy_node()
        rclpy.try_shutdown()


if __name__ == "__main__":
    main()
