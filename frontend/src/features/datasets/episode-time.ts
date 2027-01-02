/** 格式化录制的相对时刻和相机名称，保留未知机位的原始名称。 */

import type { ActionSegment } from "../../adapters/datasets/datasets";

/** 把秒数格式化为分:秒，播放器可以展示到百分之一秒。 */
export function clock(seconds: number, precise = false) {
  const hundredths = Math.round(Math.max(0, seconds) * 100);
  const minutes = Math.floor(hundredths / 6000);
  const whole = String(Math.floor(hundredths / 100) % 60).padStart(2, "0");
  const fraction = precise
    ? "." + String(hundredths % 100).padStart(2, "0")
    : "";
  return minutes + ":" + whole + fraction;
}

/** 优先使用常见相机的中文名；未知机位显示实际名称。 */
export function cameraLabel(key: string) {
  const name = key.replace(/^observation\.images\./, "");
  switch (name) {
    case "front":
      return "前置相机";
    case "wrist":
      return "腕部相机";
    case "head":
    case "head_cam_h":
      return "头部相机";
    case "left_wrist":
      return "左腕相机";
    case "right_wrist":
      return "右腕相机";
    default:
      return name;
  }
}

/** 与 LeRobot 读取器一致，使用不早于指令时间的首帧，兼容 float32 舍入。 */
export function startFrame(start: number, fps: number) {
  const floor = Math.floor(start * fps);
  return floor / fps >= start || Math.fround(floor / fps) === start
    ? floor
    : Math.ceil(start * fps);
}

/** 指令可在准备阶段生效，旧标注跟随动作起点。 */
export function instructionFrame(segment: ActionSegment, fps: number) {
  return startFrame(segment.subtask_start ?? segment.start, fps);
}

/** 观察区间结束或遇到空指令时，继续使用上一条生效指令。 */
export function activeInstruction(
  segments: ActionSegment[] | undefined,
  frame: number,
  fps: number,
) {
  return segments?.findLast(
    (segment) =>
      segment.subtask?.trim() && instructionFrame(segment, fps) <= frame,
  );
}
