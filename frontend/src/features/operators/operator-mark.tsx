/** 用后端目录选择算子图标，不推断执行状态。 */
import {
  Boxes,
  SquarePlay,
  ShieldCheck,
  ScanLine,
  Layers,
  ClipboardCheck,
  type LucideIcon,
} from "lucide-react";

/** 与目录图标字段对应，未声明图标的算子沿用通用标识。 */
const marks = new Map<string, LucideIcon>([
  ["video", SquarePlay],
  ["privacy", ShieldCheck],
  ["precheck", ScanLine],
  ["depth", Layers],
  ["quality", ClipboardCheck],
]);

/** 广场与详情共用的算子标识。 */
export function OperatorMark({ icon }: { icon?: string }) {
  const Icon = marks.get(icon ?? "") ?? Boxes;
  const tool = Icon === Boxes;
  return (
    <span className={"operator-mark" + (tool ? " operator-mark-tool" : "")}>
      <Icon size={21} aria-hidden />
    </span>
  );
}
