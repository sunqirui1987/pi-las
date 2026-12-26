/** 正式运行记录只负责读取，不提交或修改工作流。 */
import { useEffect, useState } from "react";
import { listRuns, type WorkflowRun } from "../../adapters/workflows/runs";
import { runIsActive } from "./use-run-status";

/** 面板打开后读取最近记录，有活动项时持续刷新。 */
export function useRunHistory(workflow: string) {
  const [retry, setRetry] = useState(0);
  const [items, setItems] = useState<WorkflowRun[]>();
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    setError("");

    async function poll() {
      try {
        const result = await listRuns(workflow, controller.signal);
        if (controller.signal.aborted) return;
        setItems(result.items);
        if (result.items.some((item) => runIsActive(item.status))) {
          timer = setTimeout(() => void poll(), 2000);
        }
      } catch (error) {
        if (controller.signal.aborted) return;
        setError(error instanceof Error ? error.message : "无法读取运行记录。");
      }
    }

    void poll();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [workflow, retry]);

  return { items, error, refresh: () => setRetry((value) => value + 1) };
}
