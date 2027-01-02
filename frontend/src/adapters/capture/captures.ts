/** 采集控制台只使用登录会话。设备程序独立使用 Bearer 凭证。 */
import { jsonWrite, request } from "../shared/http";

const root = "/internal/captures";

/** 个人采集记录不含可用于上报的凭证。 */
export type Recording = {
  api_key_id?: string;
  id: string;
  name: string;
  device?: string;
  recorded_at?: string;
  duration_ns?: number;
  dataset_id?: string;
  managed: boolean;
  format?: string;
  topics?: Topic[];
  task?: string;
  failure?: string;
  failure_detail?: string;
  state:
    | "LAUNCHING"
    | "FAILED"
    | "STARTING"
    | "STOPPING"
    | "WAITING"
    | "RECEIVING"
    | "SEALED"
    | "ABORTED"
    | "EXPIRED";
  parts: number;
  bytes: number;
  expires_at: string;
};

/** 查询当前成员的个人采集进度。 */
export function listRecordings(signal: AbortSignal) {
  return request<Recording[]>(root, { signal });
}

/** 创建录制，只传递关联 Key 的公开编号。 */
export function createRecording(name: string, keyID: string, key: string) {
  return request<Recording>(
    root,
    jsonWrite("POST", key, { name, api_key_id: keyID }),
  );
}

/** 只变更本人有效 API 录制的 Key 关联，不重置上传进度。 */
export function bindRecordingKey(id: string, key: string, keyID: string) {
  return request<boolean>(
    root + "/" + encodeURIComponent(id) + "/key",
    jsonWrite("POST", key, { api_key_id: keyID }),
  );
}

/** 对同一封存原件最多登记一次。 */
export function registerRecording(id: string, name: string, key: string) {
  return request<{ dataset_id: string }>(
    root + "/" + encodeURIComponent(id) + "/register",
    jsonWrite("POST", key, { name }),
  );
}

/** 按实际输出格式下载本人已封存的数据集。 */
export function recordingURL(id: string) {
  return root + "/" + encodeURIComponent(id) + "/download";
}

/** 停止接收并删除没有共享引用的个人原件。 */
export function deleteRecording(id: string, key: string) {
  return request<unknown>(root + "/" + encodeURIComponent(id), {
    method: "DELETE",
    headers: { "Idempotency-Key": key },
  });
}

/** 只提交当前成员的订阅意图，网关将等待进程排空尾片。 */
export function controlReceiver(id: string, action: "stop", key: string) {
  return request<unknown>(
    root + "/" + encodeURIComponent(id) + "/receiver",
    jsonWrite("POST", key, { action }),
  );
}

/** 明确声明动作话题，封存时按通道标称频率对齐。 */
export type Topic = {
  key: string;
  topic: string;
  message_type: string;
  hz: number;
  action?: boolean;
};

/** 获取网关实际配置的 DDS 域和允许加载的消息类型。 */
export function receiverOptions(signal: AbortSignal) {
  return request<{
    domain_id: number;
    types: string[];
    action_types: string[];
  }>(root + "/ros2", {
    signal,
  });
}

/** 只提交订阅计划，实际进程状态以采集列表为准。 */
export function launchReceiver(
  plan: {
    task: string;
    name: string;
    device: string;
    robot_type?: string;
    seconds: number;
    streams: Topic[];
  },
  key: string,
) {
  return request<Recording>(root + "/ros2", jsonWrite("POST", key, plan));
}
