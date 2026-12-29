/** 管理工作流列表筛选、工作流维护和最近状态刷新。 */
import { useEffect, useState } from "react";
import {
  createFlow,
  deleteFlow,
  listFlows,
  type WorkflowListItem,
} from "../../adapters/workflows/workflows";
import { useResource } from "../shared/use-resource";
import { useTask } from "../shared/use-task";

/** 创建成功后回到列表并显示新工作流，失败时保留弹窗和名称。 */
export function useWorkflowList() {
  const resource = useResource(listFlows);
  const task = useTask();
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [deleting, setDeleting] = useState<WorkflowListItem>();
  const { value, error, refresh } = resource;
  const hasActiveRun = value?.items.some(
    ({ last_run_status }) =>
      last_run_status === "PENDING" || last_run_status === "RUNNING",
  );
  const items = resource.value?.items.filter((item) =>
    item.name.toLowerCase().includes(query.trim().toLowerCase()),
  );

  useEffect(() => {
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, [refresh]);

  useEffect(() => {
    if (!hasActiveRun || error) {
      return;
    }
    const timer = window.setTimeout(refresh, 2500);
    return () => window.clearTimeout(timer);
  }, [hasActiveRun, error, refresh, value]);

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

  /** 等服务端确认保存后再关闭弹窗并刷新目录。 */
  function submit() {
    const trimmedName = name.trim();
    if (!trimmedName || task.busy) {
      return;
    }
    void task.run(async () => {
      await createFlow(trimmedName);
      setCreating(false);
      setQuery("");
      resource.refresh();
    });
  }

  /** 只为没有运行快照且可维护的工作流打开删除确认。 */
  function openDelete(item: WorkflowListItem) {
    if (item.deletable) {
      setDeleting(item);
    }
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
