/** 统一数据集列表与详情的来源、格式和状态。 */
import type { Dataset } from "../../adapters/datasets/datasets";

/** 按服务端登记类型显示来源。 */
export function sourceLabel(source: Dataset["source"], published?: boolean) {
  if (published) return "工作流结果";
  if (source === "KODO") return "录制目录";
  if (source === "TARGET") return "保存目标";
  return "—";
}

/** 显示人可读格式，保留服务端新增标识的可见性。 */
export function formatLabel(format: Dataset["format"]) {
  return format === "LEROBOT_V3" ? "LeRobot V3" : format;
}

/** 根据服务端登记类型显示可用状态。 */
export function statusLabel(item: Dataset) {
  if (item.source === "UNBOUND") return "待绑定";
  if (item.source === "TARGET") return "待写入";
  return "可用";
}
