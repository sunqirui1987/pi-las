/** 管理工作流列表筛选、工作流维护和最近状态刷新。 */
import { useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import {
  createFlow,
  deleteFlow,
  listFlows,
  workflowHistoryPath,
  workflowHistorySelection,
  type WorkflowListItem,
} from "../../adapters/workflows/workflows";
import { useResource } from "../shared/use-resource";
import { useWorkflowTransfer } from "./use-workflow-transfer";
import { useTask } from "../shared/use-task";
import { useTaskRefresh } from "../shared/use-task-refresh";

/** 创建成功后回到列表并显示新工作流，失败时保留弹窗和名称。 */
export function useWorkflowList() {
  const resource = useResource(listFlows);
  const task = useTask();
  const { historyID, runID } = workflowHistorySelection(useSearchParams());
  const [query, setQuery] = useState("");
  const [createdIDs, setCreatedIDs] = useState<string[]>([]);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [deleting, setDeleting] = useState<WorkflowListItem>();
  const { value, error, refresh } = resource;
  const hasActiveRun = value?.items.some(
    ({ last_run_status }) =>
      last_run_status === "PENDING" || last_run_status === "RUNNING",
  );
  const search = query.trim().toLowerCase();
  const transfer = useWorkflowTransfer(
    value?.items.map((item) => item.name) ?? [],
    revealCreated,
  );
  const order = new Map(createdIDs.map((id, index) => [id, index]));
  // 目录编号不代表创建顺序，本次新建的卡片紧邻新建入口。
  const items = value?.items
    .filter((item) => item.name.toLowerCase().includes(search))
    .sort(
      (a, b) =>
        (order.get(a.workflow_id) ?? createdIDs.length) -
        (order.get(b.workflow_id) ?? createdIDs.length),
    );

  useEffect(() => {
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, [refresh]);

  useTaskRefresh(hasActiveRun && !error ? value : undefined, refresh);

  /** 只替换弹窗地址，关闭时保留卡片、搜索词与当前滚动位置。 */
  function openHistory(id: string, run?: string) {
    const path = id ? workflowHistoryPath(id, run) : "/workflows";
    window.history.replaceState(null, "", path);
  }

  /** 每次打开创建表单时清除上次取消的内容和错误。 */
  function openCreate() {
    setName("");
    task.clearError();
    setCreating(true);
  }

  /** 保存期间保持弹窗打开，避免丢失提交结果。 */
  function closeCreate() {
    if (!task.busy) {
      setCreating(false);
    }
  }

  /** 新建项集中排到目录前方，清除可能遮挡它们的旧筛选。 */
  function revealCreated(ids: string[]) {
    setCreatedIDs(ids);
    setQuery("");
    refresh();
  }

  /** 等服务端确认保存后再关闭弹窗并刷新目录。 */
  function submit() {
    const trimmedName = name.trim();
    if (!trimmedName || task.busy) {
      return;
    }
    void task.run(async () => {
      const created = await createFlow(trimmedName);
      revealCreated([created.workflow_id]);
      setCreating(false);
    });
  }

  /** 所有成员删除共享画布前都须确认。 */
  function openDelete(item: WorkflowListItem) {
    setDeleting(item);
  }

  /** 关闭确认弹窗，不触发任何请求。 */
  function closeDelete() {
    setDeleting(undefined);
  }

  /** 删除成功才刷新目录；失败由确认弹窗展示。 */
  async function confirmDelete() {
    if (!deleting) {
      return;
    }
    await deleteFlow(deleting.workflow_id);
    refresh();
  }

  return {
    resource,
    transfer,
    historyID,
    runID,
    openHistory,
    historyName: value?.items.find((item) => item.workflow_id === historyID)
      ?.name,
    items,
    query,
    setQuery,
    creating,
    name,
    setName,
    busy: task.busy,
    error: task.error,
    openCreate,
    closeCreate,
    submit,
    deleting,
    openDelete,
    closeDelete,
    confirmDelete,
  };
}
