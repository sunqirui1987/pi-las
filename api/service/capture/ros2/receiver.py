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
    """每路独立编号，按计划指定的共同时间轴切片，保留消息头及完整 CDR。"""

    def __init__(self, capture_id, key, start, source_start):
        """记录本路累计样本数与尚未封片的接收区间。"""
        self.capture_id = capture_id
        self.key = key
        self.start = start
        self.source_start = source_start
        self.publication_seq = None
        self.rows = []
        self.size = self.seq = self.count = 0
        self.first = self.last = 0

    def elapsed_ns(self):
        """按与本通道时间戳相同的时钟计算经过的纳秒，避免系统校时引入跨时钟误差。"""
        if self.source_start is not None:
            return time.time_ns() - self.source_start
        return time.monotonic_ns() - self.start

    def receive(self, data, info):
        """原始订阅回调不调用 HTTP，单个样本不能超过单片限制。"""
        elapsed = self.elapsed_ns()
        if self.source_start is None:
            t = max(self.last + 1, elapsed)
        else:
            # 含动作的录制使用同一 DDS 发布时钟，禁止用回调排队时间替代。
            t = info["source_timestamp"] - self.source_start
            if t < 0 or t > elapsed or (self.count and t <= self.last):
                raise SystemExit(5)
            # 支持发布序号的中间件可识别单帧漏收。首个序号取决于订阅开始时间。
            seq = info.get("publication_sequence_number")
            if (
                seq is not None
                and self.publication_seq is not None
                and seq != self.publication_seq + 1
            ):
                raise SystemExit(6)
            self.publication_seq = seq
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
            age = channel.elapsed_ns() - channel.first
            if channel.rows and age >= 1_000_000_000:
                channel.flush()


def record(node, plan):
    """订阅完成后通知网关，停止或到期时排空各路缓存。"""
    seconds = plan.pop("seconds")
    capture_id = plan.pop("capture_id")
    channels = []
    start = time.monotonic_ns()
    source_start = time.time_ns() if plan["clock"] == "dds_source" else None
    recorded_at = datetime.now(timezone.utc).isoformat()
    for stream in plan["streams"]:
        channel = Channel(capture_id, stream["key"], start, source_start)
        channels.append(channel)
        node.create_subscription(
            get_message(stream["message_type"]),
            stream["topic"],
            channel.receive,
            qos_profile_sensor_data,
            raw=True,
        )
    emit(capture_id, recorded_at=recorded_at, **plan)
    collect(node, channels, start, seconds)
    for channel in channels:
        channel.flush()
    if not all(channel.count for channel in channels):
        raise SystemExit(3)
    # 订阅超时只看单调时钟，分片边界与清单时长必须共用同一个时间原点。
    duration = channels[0].elapsed_ns()
    if source_start is not None and any(
        channel.last >= duration for channel in channels
    ):
        raise SystemExit(5)
    emit(
        capture_id,
        op="finish",
        duration_ns=str(duration),
        streams=[{"key": c.key, "parts": c.seq, "samples": c.count} for c in channels],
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
