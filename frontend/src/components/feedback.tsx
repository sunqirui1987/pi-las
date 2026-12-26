import { CircleAlert, LoaderCircle, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

/** 加载和失败共享同一反馈行，分别使用礼貌播报和即时提醒。 */
export function Feedback({
  kind,
  children,
  action,
}: {
  kind: "loading" | "error";
  children: ReactNode;
  action?: ReactNode;
}) {
  const failed = kind === "error";
  const Icon = failed ? CircleAlert : LoaderCircle;
  return (
    <div className={"feedback feedback-" + kind}>
      <p role={failed ? "alert" : "status"}>
        <Icon size={17} aria-hidden />
        <span>{children}</span>
      </p>
      {action}
    </div>
  );
}

/** 空结果说明原因并可选提供下一步，不将无记录当作错误。 */
export function EmptyState({
  icon: Icon,
  title,
  description,
  action,
}: {
  icon: LucideIcon;
  title: string;
  description?: string;
  action?: ReactNode;
}) {
  return (
    <div className="workspace-empty">
      <span className="feature-icon">
        <Icon size={21} aria-hidden />
      </span>
      <strong>{title}</strong>
      {description && <p className="muted">{description}</p>}
      {action}
    </div>
  );
}
