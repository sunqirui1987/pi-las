/** 按 ROS 2 声明读取当前样本。CDR 对齐从四字节封装头之后算起，数组和像素均限制分配大小。 */
import type { RecordingStream, TimedSample } from "./recording";

/** 保留通道内的单位、关节名称和独立数值列。 */
export type Reading = { name: string; value: string };

/** 图像仅允许原始像素、JPEG 或 PNG，不把设备输入当作 URL 或 HTML。 */
export type Observation =
  | {
      kind: "pixels";
      width: number;
      height: number;
      rgba: Uint8ClampedArray<ArrayBuffer>;
      format: string;
    }
  | { kind: "compressed"; src: string; format: string }
  | { kind: "values"; rows: Reading[] }
  | { kind: "info"; message: string };

/** 按消息头选择大小端，越界读取统一交给上层报告该帧异常。 */
class Cdr {
  private readonly data: DataView;
  private readonly little: boolean;
  private offset = 0;

  /** 解开 base64，拒绝未知封装版本。 */
  constructor(encoded: string) {
    const raw = Uint8Array.from(atob(encoded), (c) => c.charCodeAt(0));
    if (raw.length < 4 || raw[0] !== 0 || raw[1] > 1) {
      throw new Error("CDR 封装无效");
    }
    this.little = raw[1] === 1;
    this.data = new DataView(raw.buffer, 4);
  }

  /** 对齐后取出固定宽度的读取位置。 */
  private take(size: number) {
    const start = Math.ceil(this.offset / size) * size;
    this.offset = start + size;
    return start;
  }

  /** 读取无符号长度或尺寸。 */
  uint() {
    return this.data.getUint32(this.take(4), this.little);
  }

  /** 读取单精度浮点。 */
  float() {
    return this.data.getFloat32(this.take(4), this.little);
  }

  /** 读取双精度浮点。 */
  double() {
    return this.data.getFloat64(this.take(8), this.little);
  }

  /** 长度字段仅在载荷范围内有效。 */
  bytes() {
    const length = this.uint();
    const bytes = new Uint8Array(this.data.buffer, 4 + this.offset, length);
    this.offset += length;
    return bytes;
  }

  /** CDR 字符串长度包含末尾零字节。 */
  text() {
    const bytes = this.bytes();
    if (bytes.length > 65536 || bytes.at(-1) !== 0) {
      throw new Error("字符串长度无效");
    }
    return new TextDecoder("utf-8", { fatal: true }).decode(
      bytes.subarray(0, -1),
    );
  }

  /** 跳过发布时钟与坐标系，画面定位统一使用接收端时间。 */
  header() {
    this.uint();
    this.uint();
    this.text();
  }

  /** 关节数组数量受限，防止损坏的长度声明扩大读取量。 */
  sequence<T>(read: () => T) {
    const count = this.uint();
    if (count > 1024) {
      throw new Error("关节数量超限");
    }
    return Array.from({ length: count }, read);
  }

  /** 按行跨度读取常用 8 位图像，跳过行尾填充和单字节像素的字节序标志。 */
  image(): Observation {
    const height = this.uint();
    const width = this.uint();
    const format = this.text();
    this.take(1);
    const stride = this.uint();
    const data = this.bytes();
    const channels: Record<string, number> = {
      mono8: 1,
      "8UC1": 1,
      rgb8: 3,
      bgr8: 3,
      rgba8: 4,
      bgra8: 4,
    };
    if (!Object.hasOwn(channels, format)) {
      return { kind: "info", message: format + " · 暂无此像素编码的显示器" };
    }
    const step = channels[format];
    if (
      !height ||
      !width ||
      width > 8192 ||
      height > 8192 ||
      width * height > 8388608 ||
      stride < width * step ||
      stride * height !== data.length
    ) {
      throw new Error("尺寸与数据长度不符");
    }
    const rgba = new Uint8ClampedArray(width * height * 4);
    const reverse = format.startsWith("bgr");
    for (let y = 0; y < height; y++) {
      for (let x = 0; x < width; x++) {
        const i = y * stride + x * step;
        const dest = (y * width + x) * 4;
        rgba[dest] = data[i + (reverse ? 2 : 0)];
        rgba[dest + 1] = data[i + (step === 1 ? 0 : 1)];
        rgba[dest + 2] = data[i + (reverse || step === 1 ? 0 : 2)];
        rgba[dest + 3] = step === 4 ? data[i + 3] : 255;
      }
    }
    return { kind: "pixels", width, height, rgba, format };
  }

  /** 根据文件签名选择浏览器解码器，忽略上报的 MIME 类型。 */
  compressed(): Observation {
    const format = this.text();
    const data = this.bytes();
    const jpeg = data[0] === 255 && data[1] === 216 && data[2] === 255;
    const png = [137, 80, 78, 71, 13, 10, 26, 10].every(
      (v, i) => data[i] === v,
    );
    if (!jpeg && !png) {
      return { kind: "info", message: "当前压缩帧不是 JPEG 或 PNG" };
    }
    let raw = "";
    for (let i = 0; i < data.length; i += 16384) {
      raw += String.fromCharCode(...data.subarray(i, i + 16384));
    }
    return {
      kind: "compressed",
      format,
      src: "data:image/" + (jpeg ? "jpeg" : "png") + ";base64," + btoa(raw),
    };
  }

  /** 按 JointState 的位置、速度、力矩三个独立数组读取，不推断机械臂单位。 */
  joints(): Observation {
    const names = this.sequence(() => this.text());
    const rows: Reading[] = [];
    for (const field of ["位置", "速度", "力 / 力矩"]) {
      const values = this.sequence(() => this.double());
      if (names.length && values.length && values.length !== names.length) {
        throw new Error("关节数量不一致");
      }
      values.forEach((value, i) =>
        rows.push({
          name: (names[i] || "关节 " + (i + 1)) + " · " + field,
          value: displayNumber(value),
        }),
      );
    }
    return { kind: "values", rows };
  }
}

/** 保留六位有效数字，极小数值仍可辨认。 */
function displayNumber(value: number) {
  return String(Number(value.toPrecision(6)));
}

/** 只使用已知消息布局，未知类型显示原始长度，错误仅影响当前帧。 */
export function observation(
  stream: RecordingStream,
  sample: TimedSample,
): Observation {
  try {
    if (stream.encoding === "jsonl" && sample.values) {
      return {
        kind: "values",
        rows: sample.values.map((v, i) => ({
          name: stream.fields?.[i]?.name ?? String(i + 1),
          value: displayNumber(v) + " " + (stream.fields?.[i]?.unit ?? ""),
        })),
      };
    }
    const encoded = sample.cdr_base64 ?? "";
    const data = new Cdr(encoded);
    switch (stream.message_type) {
      case "sensor_msgs/msg/Image":
        data.header();
        return data.image();
      case "sensor_msgs/msg/CompressedImage":
        data.header();
        return data.compressed();
      case "sensor_msgs/msg/JointState":
        data.header();
        return data.joints();
      case "std_msgs/msg/Float32":
        return {
          kind: "values",
          rows: [{ name: "data", value: displayNumber(data.float()) }],
        };
      case "std_msgs/msg/Float64":
        return {
          kind: "values",
          rows: [{ name: "data", value: displayNumber(data.double()) }],
        };
      case "std_msgs/msg/String":
        return { kind: "values", rows: [{ name: "data", value: data.text() }] };
      case "geometry_msgs/msg/Twist":
        return {
          kind: "values",
          rows: [
            "linear.x",
            "linear.y",
            "linear.z",
            "angular.x",
            "angular.y",
            "angular.z",
          ].map((name) => ({ name, value: displayNumber(data.double()) })),
        };
      default:
        return {
          kind: "info",
          message:
            "当前消息 " + atob(encoded).length + " 字节，暂无此类型的解码器。",
        };
    }
  } catch {
    return {
      kind: "info",
      message: "当前样本无法解码，请核对消息类型和数据完整性。",
    };
  }
}
