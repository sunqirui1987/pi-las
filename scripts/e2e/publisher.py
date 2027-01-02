"""在 ROS 2 Jazzy 容器内为设备生成 CDR，或向本轮独立命名空间定时发布。"""

import base64
import json
import sys
import time

import rclpy
from rclpy.serialization import serialize_message
from sensor_msgs.msg import CompressedImage, JointState


def encode(sample):
    """按相机、反馈、指令顺序预序列化，以免在定时循环内读盘。"""
    names = sample["names"]
    for i, row in enumerate(sample["rows"]):
        messages = {
            key: CompressedImage(format="jpeg", data=base64.b64decode(row[key]))
            for key in ("front", "wrist")
        }
        for key in ("joints", "target"):
            messages[key] = JointState(name=names, position=row[key])
        for message in messages.values():
            message.header.stamp.sec = i // 30
            message.header.stamp.nanosec = (i % 30) * 1_000_000_000 // 30
        yield {key: serialize_message(message) for key, message in messages.items()}


def publish(rows, namespace):
    """只在四路订阅全部就绪后回放一次，禁止转发到设备控制话题。"""
    rclpy.init(args=[])
    node = rclpy.create_node(
        namespace, enable_rosout=False, start_parameter_services=False
    )
    try:
        writers = {}
        for key in rows[0]:
            kind = CompressedImage if key in ("front", "wrist") else JointState
            writers[key] = node.create_publisher(kind, f"/{namespace}/{key}", 20)
        deadline = time.monotonic() + 30
        while not all(w.get_subscription_count() == 1 for w in writers.values()):
            if time.monotonic() > deadline:
                raise TimeoutError("未匹配四个订阅")
            rclpy.spin_once(node, timeout_sec=0.1)
        time.sleep(0.5)
        start = time.monotonic()
        for index, row in enumerate(rows):
            target = start + index / 30
            time.sleep(max(0, target - time.monotonic()))
            for key, data in row.items():
                writers[key].publish(data)
            if index == 0:
                start = time.monotonic()
        time.sleep(0.5)
    finally:
        node.destroy_node()
        rclpy.shutdown()


def main():
    """从标准输入读取公开样本，不接收任何工作台凭证。"""
    rows = list(encode(json.load(sys.stdin)))
    if sys.argv[1] == "cdr":
        for index, row in enumerate(rows):
            stamp = str(index * 1_000_000_000 // 30)
            print(
                json.dumps(
                    {
                        k: dict(t_ns=stamp, cdr_base64=base64.b64encode(v).decode())
                        for k, v in row.items()
                    }
                )
            )
    else:
        publish(rows, sys.argv[1])


if __name__ == "__main__":
    main()
