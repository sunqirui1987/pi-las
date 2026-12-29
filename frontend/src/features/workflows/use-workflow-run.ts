/** 画布运行固定一个数据集与已确认修订，按原回执轮询。 */
import { useCallback, useRef, useState } from "react";
import {
  isReadableDataset,
  listDatasets,
} from "../../adapters/datasets/datasets";
import {
  getRun,
  submitRun,
  type Run,
  type RunInput,
} from "../../adapters/workflows/workflows";
import { ApiError, type ApiProblem } from "../../adapters/shared/http";
import { useResource } from "../shared/use-resource";
import { useTaskRefresh } from "../shared/use-task-refresh";

/** 按需要读取共享输入；待绑定登记不能发起运行。 */
export function useWorkflowInputs(enabled: boolean) {
  const load = useCallback(
    async (signal: AbortSignal) => {
      if (!enabled) return [];
      const datasets = await listDatasets("", signal);
      return datasets.items.filter(isReadableDataset);
    },
    [enabled],
  );
  return useResource(load);
}

/** 画布和运行详情只查询持久化状态，包括刷新后的同一编号。 */
export function useRunReceipt(
  workflowID: string,
  runID: string,
  accepted?: Run,
) {
  const load = useCallback(
    (signal: AbortSignal) =>
      runID ? getRun(workflowID, runID, signal) : Promise.resolve(undefined),
    [workflowID, runID],
  );
  const detail = useResource(load);
  const run =
    detail.value ?? (accepted?.run_id === runID ? accepted : undefined);
  const status = detail.value?.status;
  const active = status === "PENDING" || status === "RUNNING";
  useTaskRefresh(
    !detail.error && active ? detail.value : undefined,
    detail.refresh,
  );
  return { ...detail, value: run, loading: detail.loading && !run };
}

/** 重试相同输入时复用幂等键，避免网络失败后重复受理。 */
export function useWorkflowSubmit(workflowID: string) {
  const [problem, setProblem] = useState<ApiProblem>();
  const inFlight = useRef(false);
  const attempt = useRef<{ payload: string; key: string }>(null);

  /** 开始新一轮运行准备时清除上次错误，保留未确认的提交键。 */
  function clearError() {
    setProblem(undefined);
  }

  /** 只有收到已保存的回执才清除这次提交的幂等键。 */
  async function submit(input: RunInput) {
    if (inFlight.current) return;
    inFlight.current = true;
    const payload = JSON.stringify(input);
    if (attempt.current?.payload !== payload) {
      attempt.current = { payload, key: crypto.randomUUID() };
    }
    try {
      const run = await submitRun(workflowID, input, attempt.current.key);
      attempt.current = null;
      return run;
    } catch (failure) {
      setProblem(
        failure instanceof ApiError
          ? { ...failure.problem, message: failure.message }
          : { message: "运行未确认，请重试。" },
      );
    } finally {
      inFlight.current = false;
    }
  }

  return { submit, clearError, problem };
}
