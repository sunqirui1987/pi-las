/** 目录把已公开的分类和端口转换成可读名称，不读取私有配置。 */
import type { Operator } from "../../adapters/operators/catalog";

/** 显示数据集端口；未知类型仍以契约标识表示。 */
export function portLabel(type: string) {
  return type === "pi.lerobot.dataset@1" ? "LeRobot V3 数据集" : type;
}

/** 外部算子显示业务类型，内置节点通过来源识别。 */
export function operatorKindLabel(item: Pick<Operator, "source" | "category">) {
  if (item.source === "BUILTIN") return "内置节点";
  if (item.category === "大模型") return "大模型算子";
  if (item.category === "普通 API") return "普通 API 算子";
  return item.category || "未分类";
}
