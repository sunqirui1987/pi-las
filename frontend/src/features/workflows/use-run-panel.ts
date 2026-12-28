/** 管理运行提交、回执恢复及进度刷新。 */
import { useCallback, useEffect, useRef, useState } from "react";
import { listDatasets } from "../../adapters/datasets/datasets";
import {
  getRun,
  listRuns,
  submitRun,
  type RunInput,
} from "../../adapters/workflows/workflows";
import { useResource } from "../shared/use-resource";

/** 列出已登记数据集，过滤步骤放在展示所用的业务状态内。 */
function loadDatasets(signal: AbortSignal) {
  return listDatasets("", signal);
}

/** 刷新只查询持久化状态，重试受理复用同一个幂等键。 */
export function useRunPanel(
  id: string,
  selected: string,
  onSelect: (id: string) => void,
  enabled: boolean,
) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const key = useRef<{ payload: string; key: string }>(null);
  const loadHistory = useCallback(
    (signal: AbortSignal) => listRuns(id, signal),
    [id],
  );
  const loadRun = useCallback(
    (signal: AbortSignal) =>
      selected ? getRun(id, selected, signal) : Promise.resolve(null),
    [id, selected],
  );
  const loadInput = useCallback(
    (signal: AbortSignal) =>
      enabled ? loadDatasets(signal) : Promise.resolve({ items: [] }),
    [enabled],
  );
  const history = useResource(loadHistory);
  const detail = useResource(loadRun);
  const inputs = useResource(loadInput);
  const active =
    detail.value?.status === "PENDING" || detail.value?.status === "RUNNING";
  const refreshDetail = detail.refresh;
  const refreshHistory = history.refresh;
  useEffect(() => {
    if (!active || detail.error) return;
    const timer = window.setTimeout(() => {
      refreshDetail();
      refreshHistory();
    }, 1300);
    return () => window.clearTimeout(timer);
  }, [active, detail.value, detail.error, refreshDetail, refreshHistory]);

  /** 确认后把运行编号保留在页面地址。 */
  async function submit(input: RunInput) {
    if (busy) return;
    setError("");
    setBusy(true);
    const payload = JSON.stringify(input);
    if (key.current?.payload !== payload)
      key.current = { payload, key: crypto.randomUUID() };
    try {
      const result = await submitRun(id, input, key.current.key);
      key.current = null;
      onSelect(result.run_id);
      refreshHistory();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "运行未确认，请重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  return { history, detail, inputs, submit, busy, error };
}
