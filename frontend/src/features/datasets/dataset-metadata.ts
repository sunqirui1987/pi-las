/** 统一数据集列表与详情的来源和状态。 */
import type { Dataset } from "../../adapters/datasets/datasets";

/** 按服务端登记类型显示来源。 */
export function sourceLabel(source: Dataset["source"]) {
  if (source === "KODO") return "录制目录";
  return "—";
}

/** 根据服务端登记类型显示可用状态。 */
export function statusLabel(item: Dataset) {
  if (item.source === "UNBOUND") return "待绑定";
  return "可用";
}
