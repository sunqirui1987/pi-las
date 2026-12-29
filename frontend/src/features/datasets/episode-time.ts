/** 格式化录制的相对时刻和相机名称，保留未知机位的原始名称。 */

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
  const name = key.replace(/^observation.images./, "");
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
