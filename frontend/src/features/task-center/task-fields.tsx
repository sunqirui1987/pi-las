/** 任务列表和详情共用类型、时间和状态文案。 */
import type { TaskSummary } from "../../adapters/task-center/tasks";

/** 按平台用途显示任务来源。 */
export const taskKindText: Record<TaskSummary["kind"], string> = {
  console: "算子运行",
  test: "资格测试",
  workflow: "工作流运行",
};

/** 将已保存状态映射为简短中文名称。 */
const statusText: Record<TaskSummary["status"], string> = {
  PENDING: "排队中",
  RUNNING: "运行中",
  COMPLETED: "成功",
  FAILED: "失败",
  TIMEOUT: "超时",
};

/** 保留原始时间值，按浏览器时区显示给操作人。 */
export function TaskTime({ value }: { value: string }) {
  return (
    <time dateTime={value}>{new Date(value).toLocaleString("zh-CN")}</time>
  );
}

/** 状态始终使用文字，颜色只辅助区分。 */
export function TaskStatus({ status }: { status: TaskSummary["status"] }) {
  return (
    <span className="pill task-center-status" data-status={status}>
      {statusText[status]}
    </span>
  );
}
