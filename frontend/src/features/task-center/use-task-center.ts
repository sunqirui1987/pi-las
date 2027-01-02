/** 任务面板只在当前视图挂载时读取数据，离开即取消查询。 */
import { useCallback, useState, useEffect } from "react";
import {
  changeTaskVisibility,
  type TaskGroup,
  type TaskRemoval,
  type TaskBatch,
  getTaskDetail,
  listTasks,
  type TaskSummary,
} from "../../adapters/task-center/tasks";
import { useResource } from "../shared/use-resource";
import {
  notifyTaskVisibility,
  useTaskRefresh,
} from "../shared/use-task-refresh";

/** 任务清理后提供撤销的时长，单位为毫秒。 */
const undoWindowMs = 10000;

/** 固定确认范围及重试键，刷新不能改变弹窗里已确认的对象。 */
type RemovalPrompt = { input: TaskRemoval; label: string; key: string };

/** 控制搜索、跨页计数和批次撤销。离开列表后暂停轮询并保留筛选。 */
export function useTaskList(showing: boolean) {
  const [group, setGroup] = useState<TaskGroup>("all");
  const [query, setQuery] = useState("");
  const [cursors, setCursors] = useState([""]);
  const [prompt, setPrompt] = useState<RemovalPrompt>();
  const [undo, setUndo] = useState<{ input: TaskBatch; key: string }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const cursor = cursors[cursors.length - 1];
  const load = useCallback(
    (signal: AbortSignal) => listTasks(cursor, group, query.trim(), signal),
    [cursor, group, query],
  );
  const page = useResource(load);
  useTaskRefresh(
    showing && !prompt && !busy && !page.error ? page.value : undefined,
    page.refresh,
  );
  useEffect(() => {
    if (!undo || busy || error) {
      return;
    }
    const timer = window.setTimeout(() => setUndo(undefined), undoWindowMs);
    return () => window.clearTimeout(timer);
  }, [undo, busy, error]);

  /** 成功后重新读取列表，撤销只恢复上一次批次。 */
  async function submit() {
    const operation = prompt ?? undo;
    if (!operation || busy) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await changeTaskVisibility(operation.input, operation.key);
      if ("batch" in operation.input) {
        setUndo(undefined);
      } else {
        setUndo({ input: result, key: crypto.randomUUID() });
        setPrompt(undefined);
      }
      setCursors([""]);
      page.retry();
      notifyTaskVisibility();
    } catch (reason) {
      setError(
        reason instanceof Error ? reason.message : "列表更新未确认，请重试。",
      );
      page.refresh();
    } finally {
      setBusy(false);
    }
  }

  /** 分类和关键词改变时弃用上一组游标，防止从中间页开始。 */
  function filter(nextGroup: TaskGroup, nextQuery: string) {
    setCursors([""]);
    setGroup(nextGroup);
    setQuery(nextQuery);
  }

  /** 每次打开确认框都保留独立的幂等键。 */
  function confirm(input: TaskRemoval, label: string) {
    setPrompt({ input, label, key: crypto.randomUUID() });
    setError("");
  }

  /** 取消本次清理，原有批次仍然可撤销。 */
  function cancel() {
    setPrompt(undefined);
    setError("");
  }
  return {
    page,
    group,
    query,
    filter,
    cursors,
    setCursors,
    prompt,
    confirm,
    cancel,
    submit,
    undo,
    busy,
    error,
  };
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
