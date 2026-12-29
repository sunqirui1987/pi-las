/** 目录和运行记录共用本人回执的时间、状态与可访问文字。 */
import {
  CircleCheck,
  CircleDashed,
  CircleX,
  Clock3,
  LoaderCircle,
} from "lucide-react";
import type { RunStatus } from "../../adapters/workflows/workflows";
import { runStatusText } from "./run-status";

const statusIcons = {
  PENDING: Clock3,
  RUNNING: LoaderCircle,
  COMPLETED: CircleCheck,
  FAILED: CircleX,
};

/** 图标和文字同时区分未运行、排队、运行和两种终态。 */
export function RunStatusLabel({ status }: { status?: RunStatus }) {
  const Icon = status ? statusIcons[status] : CircleDashed;
  return (
    <span className="workflow-status" data-status={status}>
      <Icon size={14} aria-hidden />
      {status ? runStatusText[status] : "未运行"}
    </span>
  );
}

/** 目录使用本地日历日，悬停与详情时间保留完整年月日和秒。 */
export function RunTime({
  value,
  compact,
}: {
  value: string;
  compact?: boolean;
}) {
  const date = new Date(value);
  const full = date.toLocaleString("zh-CN", { hour12: false });
  if (!compact) {
    return <time dateTime={value}>{full}</time>;
  }
  const now = new Date();
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  let label = date.toLocaleDateString("zh-CN", {
    year: date.getFullYear() === now.getFullYear() ? undefined : "numeric",
    month: "numeric",
    day: "numeric",
  });
  if (now.toDateString() === date.toDateString()) {
    label = "今天";
  } else if (yesterday.toDateString() === date.toDateString()) {
    label = "昨天";
  }
  return (
    <time dateTime={value} title={"最近运行 " + full}>
      {label}
    </time>
  );
}
