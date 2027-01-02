/** 订阅表单与网关计划一一对应，关闭后丢弃草稿，失败重试复用回执。 */
import { useRef, useState } from "react";
import {
  launchReceiver,
  receiverOptions,
  type Topic,
} from "../../adapters/capture/captures";
import { useResource } from "../shared/use-resource";

const defaultTopics: Topic[] = [
  {
    key: "joints",
    topic: "/pilas_sim/joint_states",
    message_type: "sensor_msgs/msg/JointState",
    hz: 20,
  },
  {
    key: "front",
    topic: "/pilas_sim/front",
    message_type: "sensor_msgs/msg/Image",
    hz: 20,
  },
];

/** 只在打开订阅窗口时读取网关能力，不在浏览器启动任何设备。 */
export function useReceiver(onStarted: () => void) {
  const options = useResource(receiverOptions);
  const [streams, setStreams] = useState(defaultTopics);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const attempt = useRef<{ body: string; key: string } | null>(null);

  /** 以受控字段维护话题列表，保留未修改通道。 */
  function change(index: number, values: Partial<Topic>) {
    setStreams(
      streams.map((stream, i) =>
        i === index ? { ...stream, ...values } : stream,
      ),
    );
  }

  /** 服务端确认计划后回到列表，启动失败由后台回执说明。 */
  async function submit(data: FormData) {
    if (busy || !options.value) {
      return;
    }
    const plan = {
      task: String(data.get("task")).trim(),
      name: String(data.get("name")).trim(),
      device: String(data.get("device")).trim(),
      robot_type: String(data.get("robot_type") ?? "").trim() || undefined,
      seconds: Number(data.get("seconds")),
      streams,
    };
    const body = JSON.stringify(plan);
    setBusy(true);
    setError("");
    try {
      if (attempt.current?.body !== body) {
        attempt.current = { body, key: crypto.randomUUID() };
      }
      await launchReceiver(plan, attempt.current.key);
      onStarted();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "启动失败，请重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  return {
    options,
    streams,
    busy,
    error,
    change,
    submit,
    /** 新话题默认选择标准关节状态消息。 */
    add() {
      setStreams([
        ...streams,
        {
          key: "",
          topic: "",
          message_type: "sensor_msgs/msg/JointState",
          hz: 20,
        },
      ]);
    },
    /** 至少保留一个订阅。 */
    remove(index: number) {
      setStreams(streams.filter((_, i) => i !== index));
    },
  };
}
