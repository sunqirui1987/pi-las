/** 现场 ROS 2 开发文档，发射示例由用户在本地执行。 */
import { CodeBlock } from "../../components/code-block";
import { Feedback } from "../../components/feedback";
import { receiverOptions } from "../../adapters/capture/captures";
import { useResource } from "../shared/use-resource";

const sections = [
  "快速接入",
  "Python 发射器",
  "话题与消息",
  "故障排查",
] as const;

const publisher = `"""以 20 Hz 发布关节状态，按 Ctrl+C 停止。"""
import math
import time

import rclpy
from sensor_msgs.msg import JointState


def main():
    """向演示话题发送带原始时间戳的关节反馈。"""
    rclpy.init()
    node = rclpy.create_node("joint_demo")
    output = node.create_publisher(JointState, "/pilas_sim/joint_states", 10)
    try:
        while rclpy.ok():
            sample = JointState()
            sample.header.stamp = node.get_clock().now().to_msg()
            sample.name = ["shoulder", "elbow"]
            sample.position = [0.3, math.sin(time.monotonic())]
            output.publish(sample)
            time.sleep(0.05)
    except KeyboardInterrupt:
        print("已停止发射")
    finally:
        node.destroy_node()
        rclpy.try_shutdown()


if __name__ == "__main__":
    main()`;

/** 支持直接定位到本地启动命令的文档章节。 */
export type RosSection = (typeof sections)[number];

/** 本地发射命令与网关保持同域，用户自行启动与停止节点。 */
export function RosGuide({
  section,
  setSection,
}: {
  section: RosSection;
  /** 切换本页 ROS 2 文档。 */
  setSection: (section: RosSection) => void;
}) {
  const options = useResource(receiverOptions);
  const domain = options.value?.domain_id;
  const environment = "export ROS_DOMAIN_ID=" + domain;
  return (
    <section className="card capture-doc-content" aria-label="ROS 2 开发示例">
      <div
        className="capture-options doc-tabs"
        role="group"
        aria-label="ROS 2 文档章节"
      >
        {sections.map((label) => (
          <button
            type="button"
            key={label}
            aria-pressed={section === label}
            onClick={() => setSection(label)}
          >
            {label}
          </button>
        ))}
        {domain !== undefined && (
          <code className="domain-tag">ROS_DOMAIN_ID={domain}</code>
        )}
      </div>
      {options.error && (
        <Feedback
          kind="error"
          action={<button onClick={options.retry}>重试</button>}
        >
          {options.error}
        </Feedback>
      )}
      {options.loading && <Feedback kind="loading">读取网关订阅配置…</Feedback>}
      {options.value && section === "快速接入" && (
        <div className="capture-columns">
          <div className="capture-instructions">
            <h3>用本地发射器联调</h3>
            <ol className="doc-steps">
              <li>
                <strong>启动网关接收器</strong>
                <p>
                  保留默认的两路 20 Hz 订阅。关节话题 /pilas_sim/joint_states
                  使用 sensor_msgs/msg/JointState，图像话题 /pilas_sim/front
                  使用 sensor_msgs/msg/Image。
                </p>
              </li>
              <li>
                <strong>下载脚本并在本机运行</strong>
                <p>
                  点击「下载本地发射器」，在保存 ros_publisher.py
                  的文件夹打开终端。示例每 5
                  秒显示两路匹配的订阅数。已有发射器时，按实际话题配置接收器，移除未发布的话题。
                </p>
              </li>
              <li>
                <strong>确认收包并登记</strong>
                <p>
                  采集状态从「等待消息」变为「接收中」后，等待到期或点击「停止接收并封存」。每路都有消息才能登记。示例服务在本地按
                  Ctrl+C 停止。
                </p>
              </li>
            </ol>
          </div>
          <div>
            <h3>在脚本目录运行 · 二选一</h3>
            <p className="capture-tip">
              没有安装 ROS 2 或提示缺少 rclpy 时，启动支持 host 网络的 Docker
              即可。无需下载项目源码。
            </p>
            <CodeBlock
              language="Docker · 自带 ROS 2"
              label="复制本地启动命令"
              code={[
                "docker run --rm --init -i --network host",
                "-e ROS_DOMAIN_ID=" + domain,
                "-e FASTDDS_BUILTIN_TRANSPORTS=UDPv4",
                "ros:jazzy-ros-core python3 -u - < ros_publisher.py",
              ].join(" ")}
            />
            <p className="capture-tip">
              仅当本机 Python 可以导入 rclpy 和 sensor_msgs
              时，才使用下面的命令。
            </p>
            <CodeBlock
              language="Python 3 · ROS 2"
              label="复制脚本启动命令"
              code={"ROS_DOMAIN_ID=" + domain + " python3 ros_publisher.py"}
            />
            <p className="capture-tip">
              已有设备时，在设备端查询话题和消息类型
            </p>
            <CodeBlock
              language="ROS 2 CLI"
              label="复制话题查询命令"
              code={environment + "\nros2 topic list -t"}
            />
          </div>
        </div>
      )}
      {options.value && section === "Python 发射器" && (
        <div className="capture-columns">
          <div className="capture-instructions">
            <h3>用 rclpy 发布关节状态</h3>
            <p>
              保存为 joint_demo.py。在订阅弹窗只保留
              /pilas_sim/joint_states，选择
              sensor_msgs/msg/JointState，启动接收后执行以下命令。
            </p>
            <CodeBlock
              language="Bash"
              label="复制发射器运行命令"
              code={environment + "\npython3 joint_demo.py"}
            />
            <p>
              ROS 2 发布器无需工作台 API
              Key。示例只发送关节反馈，不向机器人发送动作指令。
            </p>
          </div>
          <CodeBlock
            language="Python 3 · rclpy"
            label="复制 Python 发射器"
            code={publisher}
          />
        </div>
      )}
      {options.value && section === "话题与消息" && (
        <div className="capture-columns">
          <div className="capture-instructions">
            <h3>订阅规则</h3>
            <dl>
              <dt>话题和时长</dt>
              <dd>
                每次 1 至 8 个不重复的绝对话题，录制 1 至 3600
                秒。按最低相机标称频率对齐，无相机时按最高通道频率对齐。
              </dd>
              <dt>QoS 与时间</dt>
              <dd>
                订阅使用 sensor data QoS，含动作时按 DDS
                发布时间对齐，需同步各设备时钟。每个话题只用一个发布器。检测到发布序号不连续或指令期间断流超过两个标称周期时，录制会失败。纯观测按接收端单调时钟记录。
              </dd>
              <dt>下载与回放</dt>
              <dd>
                封存后可下载 LeRobot ZIP。JointState 默认写入
                observation.state。只有实际控制指令话题才勾选「写为动作指令」生成
                action 列，Image 和 CompressedImage 写入
                MP4。未解析的消息保留为独立的 CDR
                特征。登记后可在数据集页回放采集通道。
              </dd>
            </dl>
          </div>
          <div>
            <h3>网关支持的消息类型</h3>
            <div className="ros-types">
              {options.value.types.map((type) => (
                <code key={type}>{type}</code>
              ))}
            </div>
          </div>
        </div>
      )}
      {options.value && section === "故障排查" && (
        <div className="capture-columns">
          <div className="capture-instructions">
            <h3>一直在等待消息</h3>
            <p>
              确认两端 DDS 域相同，话题、消息类型完全匹配。检查网络是否允许 DDS
              发现与数据传输。仅能打开工作台网页还不足以建立订阅。
            </p>
            <CodeBlock
              language="Bash"
              label="复制诊断命令"
              code={
                environment +
                "\nros2 topic info /pilas_sim/joint_states --verbose\nros2 topic hz /pilas_sim/joint_states"
              }
            />
          </div>
          <div className="capture-instructions">
            <h3>订阅失败或无法封存</h3>
            <dl>
              <dt>未启动</dt>
              <dd>
                检查网关的 rclpy 环境或本机 Docker
                镜像。确认接收器已启动，再检查本机发射服务的订阅匹配数。
              </dd>
              <dt>部分话题为空</dt>
              <dd>
                取消未发布的话题，再开始新录制。Docker Desktop
                和宿主机之间的多播可能不通。
              </dd>
              <dt>容量不足</dt>
              <dd>
                每片最多 8 MiB，每条录制最多 4096 片、256
                MiB。缩短时长或订阅压缩图像。
              </dd>
            </dl>
          </div>
        </div>
      )}
    </section>
  );
}
