/** 录制元数据共享显示规则，不以上传时间填补未知的录制起点。 */

/** 使用当前浏览器时区显示采集起点。 */
export function recordingTime(value?: string) {
  if (!value) {
    return "未提供";
  }
  return new Date(value).toLocaleString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
}

/** 将录制纳秒数换算为秒，保留一位小数。 */
export function recordingDuration(duration?: number) {
  return duration === undefined ? "" : (duration / 1e9).toFixed(1) + " 秒";
}
