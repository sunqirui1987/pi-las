/** 任务面板只在当前视图挂载时读取数据，离开即取消查询。 */
import { useCallback, useEffect } from "react";
import {
  getTaskDetail,
  listTasks,
  type TaskSummary,
} from "../../adapters/task-center/tasks";
import { useResource } from "../shared/use-resource";

const refreshDelayMs = 3000;

/** 一次读取成功后再计时，避免请求重叠；失败由用户选择重试。 */
function useRefreshAfter<T>(value: T | undefined, refresh: () => void) {
  useEffect(() => {
    if (value === undefined) return;
    const timer = window.setTimeout(refresh, refreshDelayMs);
    return () => window.clearTimeout(timer);
  }, [value, refresh]);
}

/** 刷新当前页的任务状态，保持用户选择的分页边界。 */
export function useTaskPage(cursor: string) {
  const load = useCallback(
    (signal: AbortSignal) => listTasks(cursor, signal),
    [cursor],
  );
  const page = useResource(load);
  useRefreshAfter(page.error ? undefined : page.value, page.refresh);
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
  useRefreshAfter(
    !detail.error && active ? detail.value : undefined,
    detail.refresh,
  );
  return detail;
}
