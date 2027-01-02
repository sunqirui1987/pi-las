/** 画布运行固定各输入数据集与已确认修订，按原回执轮询。 */
import { useCallback, useMemo, useRef, useState } from "react";
import {
  isReadableDataset,
  getDataset,
} from "../../adapters/datasets/datasets";
import {
  getRun,
  listRuns,
  submitRun,
  preflight,
  type Run,
  type RunInput,
} from "../../adapters/workflows/workflows";
import { ApiError, type ApiProblem } from "../../adapters/shared/http";
import { useResource } from "../shared/use-resource";
import { useCatalog } from "../datasets/use-catalog";
import {
  useTaskRefresh,
  useTaskVisibilityRefresh,
} from "../shared/use-task-refresh";

/** 按需要读取共享输入；待绑定登记不能发起运行。 */
export function useWorkflowInputs(ids: string[]) {
  const catalog = useCatalog("ready");
  const rows = catalog.value?.items;
  const missing = JSON.stringify(
    Array.from(new Set(ids)).filter(
      (id) => id && !rows?.some((item) => item.dataset_id === id),
    ),
  );
  const load = useCallback(
    async (signal: AbortSignal) => {
      if (!rows) {
        return [];
      }
      const pinned: string[] = JSON.parse(missing);
      return Promise.all(pinned.map((id) => getDataset(id, signal)));
    },
    [missing, rows],
  );
  const fixed = useResource(load);
  const value = useMemo(
    () => rows && [...rows, ...(fixed.value ?? [])].filter(isReadableDataset),
    [rows, fixed.value],
  );
  return {
    ...catalog,
    error: catalog.error ?? fixed.error,
    loading: catalog.loading || fixed.loading,
    /** 保留当前筛选和分页，重新请求读取失败的部分。 */
    retry: catalog.error ? catalog.retry : fixed.retry,
    value,
    search: (text: string) => catalog.filter(text, "ready"),
  };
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
  useTaskVisibilityRefresh(detail.refresh);
  const run =
    detail.value ?? (accepted?.run_id === runID ? accepted : undefined);
  const status = detail.value?.status;
  const active = status === "PENDING" || status === "RUNNING";
  useTaskRefresh(
    !detail.error && active ? detail.value : undefined,
    detail.refresh,
  );
  return {
    ...detail,
    hidden: run?.hidden_from_history,
    value: run?.hidden_from_history ? undefined : run,
    loading: detail.loading && !run,
  };
}

/** 历史弹窗只在打开详情后读取步骤，关闭详情后同步列表摘要。 */
export function useRunHistory(workflowID: string, runID: string) {
  const loadHistory = useCallback(
    (signal: AbortSignal) => listRuns(workflowID, signal),
    [workflowID],
  );
  const history = useResource(loadHistory);
  useTaskVisibilityRefresh(history.refresh);
  const detail = useRunReceipt(workflowID, runID);
  const active = history.value?.items.some(
    (item) => item.status === "PENDING" || item.status === "RUNNING",
  );
  // 第二层弹窗打开时暂停底层刷新，避免同时轮询摘要和详情。
  useTaskRefresh(
    !runID && active && !history.error ? history.value : undefined,
    history.refresh,
  );
  return { history, detail };
}

/** 重试相同输入时复用幂等键，避免网络失败后重复受理。 */
export function useWorkflowSubmit(workflowID: string) {
  const [problem, setProblem] = useState<ApiProblem>();
  const inFlight = useRef(false);
  const attempt = useRef<{ payload: string; key: string; request: RunInput }>(
    null,
  );

  /** 开始新一轮运行准备时清除上次错误，保留未确认的提交键。 */
  function clearError() {
    setProblem(undefined);
  }

  /** 只有收到已保存的回执才清除这次提交的幂等键。 */
  async function submit(input: RunInput, basis?: string) {
    if (inFlight.current) return;
    inFlight.current = true;
    const payload = JSON.stringify(input);
    try {
      // 网络失败时沿用首次提交的预检依据和幂等键，避免已受理运行被二次预检阻挡。
      if (attempt.current?.payload !== payload) {
        if (!basis) {
          const preview = await preflight(workflowID, input);
          if (!preview.runnable) {
            setProblem(preview.issues[0] ?? { message: "预检未通过" });
            return;
          }
          basis = preview.basis;
        }
        attempt.current = {
          payload,
          key: crypto.randomUUID(),
          request: { ...input, basis },
        };
      }
      const run = await submitRun(
        workflowID,
        attempt.current.request,
        attempt.current.key,
      );
      attempt.current = null;
      return run;
    } catch (failure) {
      if (failure instanceof ApiError && failure.problem.field === "basis") {
        attempt.current = null;
      }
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

/** 仅在画布已保存且数据集可用时预检，取消过时请求。 */
export function usePreflight(id: string, input?: RunInput) {
  const payload = input ? JSON.stringify(input) : "";
  const load = useCallback(
    (signal: AbortSignal) => {
      if (!payload) {
        return Promise.resolve(undefined);
      }
      return preflight(id, JSON.parse(payload) as RunInput, signal);
    },
    [id, payload],
  );
  return useResource(load);
}
