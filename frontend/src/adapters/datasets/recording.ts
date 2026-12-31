/** 设备回放只读取当前通道的分片。索引和消息时间都相对同一次采集起点。 */
import { send } from "../shared/http";

/** 录制声明和封存时核对的样本量。 */
export type RecordingStream = {
  key: string;
  topic?: string;
  message_type?: string;
  encoding: "cdr" | "jsonl";
  fields?: { name: string; unit: string; dtype: string }[];
  hz: number;
  samples: number;
  parts: { seq: number; start_ns: string }[];
};

/** 传输协议使用十进制纳秒，播放位置使用相对秒。 */
export type RecordingIndex = {
  duration_ns: string;
  streams: RecordingStream[];
};

/** 只在显示对应样本时解码媒体，避免展开整段图像。 */
export type TimedSample = {
  seconds: number;
  values?: number[];
  cdr_base64?: string;
};

/** 按服务端索引读取一片原始 JSONL，格式损坏时让页面提供重试。 */
export async function readRecordingPart(
  id: string,
  channel: string,
  seq: number,
  signal: AbortSignal,
) {
  const path =
    "/internal/datasets/" +
    encodeURIComponent(id) +
    "/recording/" +
    encodeURIComponent(channel) +
    "/" +
    seq;
  const response = await send(path, { signal });
  const body = await response.text();
  const rows: TimedSample[] = [];
  for (const line of body.trimEnd().split("\n")) {
    const row = JSON.parse(line);
    const seconds = Number(row.t_ns) / 1e9;
    if (
      !Number.isFinite(seconds) ||
      seconds < 0 ||
      seconds <= (rows.at(-1)?.seconds ?? -1)
    ) {
      throw new Error("采样时间无效，请重新读取录制。");
    }
    rows.push({ seconds, values: row.values, cdr_base64: row.cdr_base64 });
  }
  return rows;
}
