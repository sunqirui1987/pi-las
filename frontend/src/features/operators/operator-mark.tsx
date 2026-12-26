/** 算子图标区分公开类型，不根据私有服务连接选择图标。 */
import { Box, Braces, Sparkles } from "lucide-react";
import type { Operator } from "../../adapters/operators/catalog";

/** 广场卡片和详情身份栏共用图标与配色。 */
export function OperatorMark({
  item,
}: {
  item: Pick<Operator, "source" | "category">;
}) {
  const isModel = item.category === "大模型";
  const isBuiltin = item.source === "BUILTIN";
  const Icon = isModel ? Sparkles : isBuiltin ? Box : Braces;
  return (
    <span className="feature-icon">
      <Icon size={21} aria-hidden />
    </span>
  );
}
