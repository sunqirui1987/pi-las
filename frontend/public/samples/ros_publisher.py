"""在用户终端独立运行的 ROS 2 示例节点。仅发布传感器数据，不发送控制命令。"""

import math

import rclpy
from rclpy.executors import ExternalShutdownException
from sensor_msgs.msg import Image, JointState


def publish(node):
    """定时发送两路同时间戳的传感器消息，允许接收器随时加入或退出。"""
    joints = node.create_publisher(JointState, "/pilas_sim/joint_states", 10)
    camera = node.create_publisher(Image, "/pilas_sim/front", 10)
    index = 0

    def send():
        """每 50 毫秒生成一对关节反馈与灰度图像，定期报告本地订阅匹配数。"""
        nonlocal index
        stamp = node.get_clock().now().to_msg()
        phase = index * math.pi / 60
        state = JointState()
        state.header.stamp = stamp
        state.name = ["shoulder", "elbow"]
        state.position = [
            0.3 + 0.65 * math.sin(phase),
            0.8 + 0.35 * math.cos(phase),
        ]
        state.effort = [max(0.0, -8 * math.cos(phase)), 0.0]
        image = Image()
        image.header.stamp = stamp
        image.header.frame_id = "front_optical"
        image.height = 48
        image.width = 64
        image.step = image.width
        image.encoding = "mono8"
        x = int(31 + 25 * math.sin(phase))
        image.data = bytes(
            235 if abs(i % 64 - x) < 3 else 24 for i in range(64 * 48)
        )
        joints.publish(state)
        camera.publish(image)
        if index % 100 == 0:
            print(
                f"已发布 {index + 1} 组，匹配订阅数 "
                f"joint_states={joints.get_subscription_count()} "
                f"front={camera.get_subscription_count()}",
                flush=True,
            )
        index += 1

    node.create_timer(0.05, send)
    print("正在发布 /pilas_sim/joint_states 和 /pilas_sim/front，按 Ctrl+C 停止。")
    rclpy.spin(node)


def main():
    """由本地终端控制节点生命周期，无需工作台凭证。"""
    rclpy.init()
    node = rclpy.create_node(
        "pilas_publisher",
        enable_rosout=False,
        start_parameter_services=False,
    )
    try:
        publish(node)
    except (KeyboardInterrupt, ExternalShutdownException):
        print("发射已停止")
    finally:
        node.destroy_node()
        rclpy.try_shutdown()


if __name__ == "__main__":
    main()
