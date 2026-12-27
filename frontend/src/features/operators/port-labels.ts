/** 目录把已公开的分类和端口转换成可读名称，不读取私有配置。 */
import type { Operator } from "../../adapters/operators/catalog";

/** 声明录制格式指南使用的公开端口标识。 */
export const lerobotDatasetPort = "pi.lerobot.dataset@1";

/** 显示数据集端口；未知类型仍以契约标识表示。 */
export function portLabel(type: string) {
  return type === lerobotDatasetPort ? "LeRobot V3 数据集" : type;
}

/** 显示代码声明的业务分类，未分类时使用通用内置标签。 */
export function operatorKindLabel(item: Pick<Operator, "category">) {
  return item.category || "内置节点";
}
