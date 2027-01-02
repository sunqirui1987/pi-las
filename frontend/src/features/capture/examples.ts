/** 设备协议的静态报文，页面仅展示文本，不读取凭证或发送请求。 */
export const captureEndpoint = "/v1/captures/{recording_id}";

const captureID = "trial-008";
const key = "grip_force";
const sha256 =
  "44b1df4a689ea9da7d76bab3d83aedbea497fbd10154cee386be3707defb9058";
const duration = "2000000000";

/** 同一段夹爪测力记录演示正常写入、断线核对和主动放弃。 */
export const operations = {
  begin: {
    title: "开始采集",
    detail:
      "现场触发开始时，先在设备上保存操作编号，再声明本次采集的全部通道。",
    fields: [
      ["capture_id", "一次操作对应一个编号，断线重启后继续使用。"],
      [
        "device / recorded_at",
        "设备名与现场开始时间（RFC 3339），留空时不推断录制时间。",
      ],
      [
        "robot_type",
        "可选的机器人型号。同型号设备使用相同值，设备编号由 device 单独记录。",
      ],
      ["task / clock", "任务描述和时间基准。所有通道对齐到同一个开始时刻。"],
      [
        "streams",
        "每路指定标识、类型、编码、标称频率，required 固定为 true。数值字段按名称、单位和类型声明顺序。",
      ],
    ],
    body: {
      task: "夹爪测力",
      robot_type: "gripper",
      device: "gripper-01",
      clock: "collector_monotonic",
      streams: [
        {
          key,
          kind: "force",
          encoding: "jsonl",
          hz: 1,
          required: true,
          fields: [{ name: "force", unit: "N", dtype: "float32" }],
        },
      ],
    },
    status: 201,
    reply: { state: "RECEIVING" },
    note: "受理后通道声明固定。示例只采集力值，关节与图像的发布示例见 ROS 2 开发文档。",
  },
  part: {
    title: "上传分片",
    detail:
      "每路独立分片，收到确认后再清理本地缓存。原始分片最多 8 MiB，JSON 请求最多 16 MiB。",
    fields: [
      ["key / seq", "声明过的通道标识和从 0 开始的片号，允许乱序到达。"],
      ["start_ns / end_ns", "相对开始时刻的纳秒字符串，包含起点，不含终点。"],
      [
        "samples / jsonl",
        "样本数与 UTF-8 文本，每行按字段顺序记录数值，保留末尾换行。",
      ],
      ["sha256", "计算原始分片字节的摘要，不能对转义后的字符串计算。"],
    ],
    body: {
      key,
      seq: 0,
      start_ns: "0",
      end_ns: duration,
      samples: 2,
      jsonl:
        '{"t_ns":"0","values":[2.1]}\n{"t_ns":"1000000000","values":[2.8]}\n',
      sha256,
    },
    status: 200,
    reply: { state: "RECEIVING", key, seq: 0, sha256, bytes: 65 },
    note: "ROS 2 通道使用 cdr 编码，话题不可重复。每行以 cdr_base64 携带完整序列化消息。",
  },
  finish: {
    title: "结束采集",
    detail: "现场结束后提交完整清单，核对每个通道的实际总量。",
    fields: [
      ["duration_ns", "从采集开始到结束的总时长，使用纳秒字符串。"],
      ["streams", "逐路列出 key、分片总数 parts 与样本总数 samples。"],
      ["gaps", "提交空数组。已知漏采的录制不能封存，请重新采集。"],
    ],
    body: {
      duration_ns: duration,
      streams: [{ key, parts: 1, samples: 2 }],
      gaps: [],
    },
    status: 200,
    reply: { state: "SEALED", format: "LEROBOT_V3" },
    note: "409 PARTS_MISSING 时按缺口补传并原样重试。200 SEALED 表示 LeRobot 数据集已生成，可在工作台登记。",
  },
  status: {
    title: "查询状态",
    detail: "提交超时、设备重启或结束后，用原操作编号查询，不重复创建录制。",
    fields: [
      ["capture_id", "使用本地持久化的原编号。查询只读，无需幂等键。"],
      [
        "confirmed_ranges",
        "已确认的片号区间，左闭右开。与本地清单核对，包括最后一片。",
      ],
      [
        "state",
        "结束后查询到 SEALED 表示 LeRobot 数据集已生成，不能再追加分片。",
      ],
    ],
    body: {},
    status: 200,
    reply: {
      state: "SEALED",
      format: "LEROBOT_V3",
      streams: [{ key, confirmed_ranges: [[0, 1]], samples: 2 }],
    },
    note: "封存会核对全部通道并生成 LeRobot。没有上报的动作或图像不会自动补齐。",
  },
  abort: {
    title: "放弃采集",
    detail: "仅在接收中放弃本次操作。放弃和结束互斥，不能删除已经封存的录制。",
    fields: [
      ["capture_id", "待放弃的操作编号，不影响同一批次的其他操作。"],
      ["reason", "放弃原因。示例表示由现场人员主动取消。"],
    ],
    body: { reason: "OPERATOR_CANCELLED" },
    status: 200,
    reply: { state: "ABORTED" },
    note: "确认放弃后停止上报，保留本地原件。下次采集使用新编号。",
  },
} as const;

/** 可在同一设备入口提交的操作名。 */
export type Operation = keyof typeof operations;

export const formats = ["请求示例", "响应示例", "cURL"] as const;

/** 同一报文派生 JSON 和命令行示例，写请求携带按分片区分的幂等键。 */
export function captureExample(
  op: Operation,
  format: (typeof formats)[number],
) {
  const example = operations[op];
  if (format === "响应示例") {
    return {
      language: "HTTP " + example.status + " · JSON",
      code: JSON.stringify(
        { capture_id: captureID, ...example.reply },
        null,
        2,
      ),
    };
  }
  const body = JSON.stringify(
    { op, capture_id: captureID, ...example.body },
    null,
    2,
  );
  if (format === "请求示例") {
    return { language: "JSON", code: body };
  }
  const lines = [
    'curl --request POST "$PILAS_BASE_URL/v1/captures/$PILAS_RECORDING_ID"',
    '  --header "Authorization: Bearer $PILAS_API_KEY"',
    '  --header "Content-Type: application/json"',
  ];
  if (op !== "status") {
    const suffix = op === "part" ? ":" + key + ":0" : "";
    lines.push(
      '  --header "Idempotency-Key: $PILAS_RECORDING_ID:' +
        captureID +
        ":" +
        op +
        suffix +
        '"',
    );
  }
  lines.push("  --data-binary '" + body + "'");
  return { language: "Shell", code: lines.join(" \\\n") };
}

/** 演示设备端从声明到封存的完整写入，不把令牌嵌入复制内容。 */
export function uploadExample(origin: string) {
  return `import os
import hashlib
import json
import urllib.request
from datetime import datetime, timezone

base = os.getenv("PILAS_BASE_URL") or ${JSON.stringify(origin)}
recording_id = os.environ["PILAS_RECORDING_ID"]
url = base.rstrip("/") + "/v1/captures/" + recording_id
api_key = os.environ["PILAS_API_KEY"]
recording = "trial-008"


def send(op, **fields):
    """每个操作按原始编号与片号重试，打印确认状态。"""
    payload = dict(op=op, capture_id=recording, **fields)
    key = f"{recording_id}:{recording}:{op}"
    if op == "part":
        key += f":{fields['key']}:{fields['seq']}"
    headers = {
        "Authorization": "Bearer " + api_key,
        "Idempotency-Key": key,
        "Content-Type": "application/json",
    }
    request = urllib.request.Request(url, json.dumps(payload).encode(), headers)
    with urllib.request.urlopen(request, timeout=15) as response:
        print(op, json.load(response)["state"])


stream = dict(key="grip_force", kind="force", encoding="jsonl", hz=1,
              required=True, fields=[dict(name="force", unit="N", dtype="float32")])
send("begin", task="夹爪测力示例", device="gripper-01", clock="collector_monotonic",
     recorded_at=datetime.now(timezone.utc).isoformat(), streams=[stream])
rows = ${JSON.stringify(operations.part.body.jsonl)}
send("part", key="grip_force", seq=0, start_ns="0", end_ns="2000000000",
     samples=2, jsonl=rows, sha256=hashlib.sha256(rows.encode()).hexdigest())
send("finish", duration_ns="2000000000", gaps=[],
     streams=[dict(key="grip_force", parts=1, samples=2)])`;
}
