/** 用后端目录选择算子图标，不推断执行状态。 */
import { Boxes, SquarePlay, Terminal } from "lucide-react";

/** 广场与详情共用的算子标识。 */
export function OperatorMark({ icon }: { icon?: string }) {
  const video = icon === "video";
  const Icon = video ? SquarePlay : icon === "terminal" ? Terminal : Boxes;
  return (
    <span className={"operator-mark" + (video ? "" : " operator-mark-tool")}>
      <Icon size={21} aria-hidden />
    </span>
  );
}
