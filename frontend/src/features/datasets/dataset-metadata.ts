/** 统一数据集列表与详情的来源和状态。 */
import type { Dataset } from "../../adapters/datasets/datasets";

/** 按服务端登记类型显示来源。 */
export function sourceLabel(source: Dataset["source"]) {
  if (source === "MULTIPLE") {
    return "多来源结果";
  }
  if (source === "CAPTURE") {
    return "设备采集";
  }
  if (source === "KODO") {
    return "录制目录";
  }
  return "—";
}

/** 根据服务端登记类型显示可用状态。 */
export function statusLabel(item: Dataset) {
  if (item.source === "UNBOUND") {
    return "待绑定";
  }
  switch (item.conversion?.state) {
    case "QUEUED":
      return "等待转换";
    case "RUNNING":
      return "转换中";
    case "FAILED":
      return "转换失败";
  }
  if (item.format && item.format !== "LEROBOT_V3") {
    return "原始录制";
  }
  return "可用";
}

/** 将原始容器或消息编码标记展示为用户熟悉的格式名称。 */
export function formatLabel(format?: string) {
  switch (format) {
    case "ROSBAG1":
      return "ROS bag 1";
    case "SQLITE3":
      return "SQLite3 (.db3)";
    case "LEROBOT_V3":
      return "LeRobot";
    case undefined:
      return "未识别";
    default:
      return format;
  }
}
