/** 分区操作与进度查询分离，关闭窗口时停止读取，已受理的批次继续执行。 */
import { useCallback, useRef, useState } from "react";
import { listLocations, resultTargets } from "../../adapters/datasets/datasets";
import {
  type BatchRequest,
  createBatch,
  retryPartition,
  getBatch,
  listBatches,
} from "../../adapters/datasets/batches";
import { listFlows, getFlow } from "../../adapters/workflows/workflows";
import { useResource } from "../shared/use-resource";
import { useTaskRefresh } from "../shared/use-task-refresh";

/** 选择工作流后才读取定义，提交时携带页面上确认过的修订。 */
export function useBatchOptions() {
  const locations = useResource(listLocations);
  const flows = useResource(listFlows);
  const targets = useResource(resultTargets);
  const [workflow, setWorkflow] = useState("");
  const definition = useResource(
    useCallback(
      (signal: AbortSignal) =>
        workflow ? getFlow(workflow, signal) : Promise.resolve(undefined),
      [workflow],
    ),
  );
  return { locations, flows, targets, workflow, setWorkflow, definition };
}

/** 进度仅刷新当前批次的一页，重复点击不能创建多个批次。 */
export function useDatasetBatches() {
  const recent = useResource(listBatches);
  const [id, setId] = useState("");
  const [failedOnly, setFailedOnly] = useState(false);
  const [history, setHistory] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const active = useRef(false);
  const intent = useRef({ payload: "", key: "" });
  const after = history.at(-1) ?? 0;
  const page = useResource(
    useCallback(
      (signal: AbortSignal) =>
        id
          ? getBatch(id, after, failedOnly, signal)
          : Promise.resolve(undefined),
      [id, after, failedOnly],
    ),
  );
  const current = page.value;
  const running =
    current &&
    !page.error &&
    ((!current.scanned && !current.scan_failure) ||
      current.completed + current.failed < current.total);
  useTaskRefresh(running ? current : undefined, page.refresh);

  /** 切换批次时不带入上个批次的游标。 */
  function select(value: string) {
    setHistory([]);
    setId(value);
    setFailedOnly(false);
    setError("");
  }

  /** 丢失响应时，相同提交保留原幂等键。 */
  async function submit(input: BatchRequest | number) {
    if (active.current) {
      return;
    }
    active.current = true;
    setBusy(true);
    setError("");
    try {
      const payload = JSON.stringify(
        typeof input === "number" ? [id, input] : input,
      );
      if (intent.current.payload !== payload) {
        intent.current = { payload, key: crypto.randomUUID() };
      }
      if (typeof input === "number") {
        await retryPartition(id, input, intent.current.key);
        page.refresh();
      } else {
        const batch = await createBatch(input, intent.current.key);
        select(batch.batch_id);
      }
      intent.current = { payload: "", key: "" };
      recent.refresh();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "提交失败，请重试。");
    } finally {
      active.current = false;
      setBusy(false);
    }
  }

  /** 切换到失败索引后从第一条失败记录开始。 */
  function filterFailures(value: boolean) {
    setFailedOnly(value);
    setHistory([]);
  }
  /** 仅使用服务端返回的下一页位置。 */
  function next() {
    if (current?.next) {
      setHistory([...history, current.next]);
    }
  }
  /** 回退到上一页的起始位置。 */
  function previous() {
    setHistory(history.slice(0, -1));
  }
  return {
    recent,
    id,
    select,
    page,
    submit,
    busy,
    error,
    after,
    failedOnly,
    filterFailures,
    next,
    previous,
  };
}
