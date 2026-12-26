/** 统一数据集列表与详情的来源、格式和状态。 */
import type { Dataset } from "../../adapters/datasets/datasets";

/** 旧记录没有来源字段时如实展示，避免按目录路径猜测。 */
export function sourceLabel(source: Dataset["source"], published?: boolean) {
  if (published) return "工作流结果";
  if (source === "UPLOAD") return "历史上传";
  if (source === "KODO") return "录制目录";
  if (source === "TARGET") return "保存目标";
  return "—";
}

/** 显示人可读格式，保留服务端新增标识的可见性。 */
export function formatLabel(format: Dataset["format"]) {
  return format === "LEROBOT_V3" ? "LeRobot V3" : format;
}

/** 待写入目标没有样本，旧登记没有初次检查数量。 */
export function statusLabel(item: Dataset) {
  if (item.source === "UNBOUND") return "待绑定";
  if (item.source === "TARGET") return "待写入";
  return item.episodes === undefined ? "已入库" : "可用";
}
