"""仅在禁网容器内向本节点发送双机位、实测值和模拟目标，运行实际接收器。"""

import json
import sys
import time
from unittest.mock import patch

import rclpy
import receiver
from sensor_msgs.msg import Image, JointState


def verify_clock():
    """系统校时后仅以同一时钟判断未来消息，仍拒绝起点之前、倒退或超前的时间。"""
    with (
        patch.object(time, "monotonic_ns", return_value=100),
        patch.object(time, "time_ns", return_value=1500),
    ):
        channel = receiver.Channel("test", "target", 0, 1000)
        channel.receive(b"x", {"source_timestamp": 1450})
        assert channel.elapsed_ns() == 500 and channel.last == 450
        for stamp in (999, 1400, 1501):
            try:
                channel.receive(b"x", {"source_timestamp": stamp})
            except SystemExit as error:
                assert error.code == 5 and channel.count == 1
            else:
                raise AssertionError("未拒绝无效 DDS 发布时间")


def verify_sequence():
    """模拟中间件序号跳变、重启及无序号三类回调，禁止把已知缺口交给封存。"""
    for seq in (43, 41, 1):
        channel = receiver.Channel("test", "target", time.monotonic_ns(), 0)
        channel.receive(
            b"x", {"source_timestamp": 1, "publication_sequence_number": 41}
        )
        try:
            channel.receive(
                b"x", {"source_timestamp": 2, "publication_sequence_number": seq}
            )
        except SystemExit as error:
            assert error.code == 6 and channel.count == 1
        else:
            raise AssertionError("未拒绝不连续的发布序号")
    channel = receiver.Channel("test", "target", time.monotonic_ns(), 0)
    channel.receive(b"x", {"source_timestamp": 1})
    channel.receive(b"x", {"source_timestamp": 2, "publication_sequence_number": None})
    assert channel.count == 2


def simulate():
    """在同一个 ROS 2 执行器内发布先观测后决策的合成周期，模拟夹爪闭合。"""
    plan = json.loads(sys.stdin.readline())
    assert plan["clock"] == "dds_source"
    rclpy.init()
    node = rclpy.create_node("isolated_capture")
    front = node.create_publisher(Image, "/fixture/front", 10)
    wrist = node.create_publisher(Image, "/fixture/wrist", 10)
    state = node.create_publisher(JointState, "/fixture/state", 10)
    target = node.create_publisher(JointState, "/fixture/target", 10)

    cycle = 0

    def send():
        """刻意反转指令轴序并加入非位置字段，验证发布保留实际轴序。"""
        nonlocal cycle
        i = cycle % 10
        cycle += 1
        names = [
            "shoulder_pan",
            "shoulder_lift",
            "elbow_flex",
            "wrist_flex",
            "wrist_roll",
            "gripper",
        ]
        for publisher, value in ((front, 32 + 12 * i), (wrist, 216 - 12 * i)):
            picture = Image(
                height=16,
                width=16,
                encoding="mono8",
                step=16,
                data=bytes([value]) * 256,
            )
            publisher.publish(picture)
        state.publish(
            JointState(
                name=names,
                position=[float(i), 2.0, 3.0, 4.0, 5.0, 90.0],
                effort=[3.0] * 6,
            )
        )
        target.publish(
            JointState(name=names[::-1], position=[10.0 + i, 5.0, 4.0, 3.0, 2.0, 1.0])
        )

    node.create_timer(0.1, send)
    try:
        receiver.record(node, plan)
    finally:
        node.destroy_node()
        rclpy.shutdown()


if __name__ == "__main__":
    verify_clock()
    verify_sequence()
    simulate()
