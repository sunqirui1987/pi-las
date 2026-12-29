/** 任务面板只在当前视图挂载时读取数据，离开即取消查询。 */
import { useCallback } from "react";
import {
  getTaskDetail,
  listTasks,
  type TaskSummary,
} from "../../adapters/task-center/tasks";
import { useResource } from "../shared/use-resource";
import { useTaskRefresh } from "../shared/use-task-refresh";

/** 刷新当前页的任务状态，保持用户选择的分页边界。 */
export function useTaskPage(cursor: string) {
  const load = useCallback(
    (signal: AbortSignal) => listTasks(cursor, signal),
    [cursor],
  );
  const page = useResource(load);
  useTaskRefresh(page.error ? undefined : page.value, page.refresh);
  return page;
}

/** 只继续刷新排队中或运行中的回执。 */
export function useTaskDetail(task: TaskSummary) {
  const load = useCallback(
    (signal: AbortSignal) => getTaskDetail(task, signal),
    [task],
  );
  const detail = useResource(load);
  const status = detail.value?.status;
  const active = status === "PENDING" || status === "RUNNING";
  useTaskRefresh(
    !detail.error && active ? detail.value : undefined,
    detail.refresh,
  );
  return detail;
}
