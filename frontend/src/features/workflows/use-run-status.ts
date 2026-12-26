/** 轮询一条已持久化的正式运行，查询失败不会重新提交。 */
import { useEffect, useState } from "react";
import { readRun, type WorkflowRun } from "../../adapters/workflows/runs";

/** 排队和执行中的运行需要继续查询。 */
export function runIsActive(status: WorkflowRun["status"] | undefined) {
  return status === "QUEUED" || status === "RUNNING";
}

/** 切换记录时取消旧查询，手动重试保留最后一次成功结果。 */
export function useRunStatus(workflow: string, runID: string | undefined) {
  const [retry, setRetry] = useState(0);
  const [result, setResult] = useState<{
    workflow: string;
    runID: string;
    run?: WorkflowRun;
    error?: string;
  }>();

  useEffect(() => {
    if (!runID) return;
    const id = runID;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;

    async function poll() {
      try {
        const run = await readRun(workflow, id, controller.signal);
        if (controller.signal.aborted) return;
        setResult({ workflow, runID: id, run });
        if (runIsActive(run.status)) {
          timer = setTimeout(() => void poll(), 1000);
        }
      } catch (error) {
        if (controller.signal.aborted) return;
        setResult((prior) => ({
          workflow,
          runID: id,
          run:
            prior?.workflow === workflow && prior.runID === id
              ? prior.run
              : undefined,
          error: error instanceof Error ? error.message : "无法读取运行状态。",
        }));
      }
    }

    void poll();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [workflow, runID, retry]);

  const current = result?.workflow === workflow && result.runID === runID;
  return {
    run: current ? result.run : undefined,
    error: current ? result.error : undefined,
    loading: Boolean(runID && !current),
    refresh: () => setRetry((value) => value + 1),
  };
}
