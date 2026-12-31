/** 只有后台仍在处理当前登记时刷新，失败任务由成员主动重试。 */
import { useRef, useState } from "react";
import {
  type Dataset,
  retryConversion,
} from "../../adapters/datasets/datasets";
import { useTaskRefresh } from "../shared/use-task-refresh";

/** 判断当前登记是否仍需轮询。 */
export function converting(item: Dataset) {
  return (
    item.conversion?.state === "QUEUED" || item.conversion?.state === "RUNNING"
  );
}

/** 请求失败时沿用同一份回执键，切换录制后重新创建。 */
export function useConversion(item: Dataset | undefined, refresh: () => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submission = useRef<{ revision: string; key: string } | null>(null);
  useTaskRefresh(item && converting(item) ? item : undefined, refresh);
  /** 只提交当前失败的修订，成功后刷新服务端真实状态。 */
  async function retry() {
    if (!item || busy || item.conversion?.state !== "FAILED") return;
    const revision = item.conversion.revision;
    if (submission.current?.revision !== revision) {
      submission.current = { revision, key: crypto.randomUUID() };
    }
    setBusy(true);
    setError("");
    try {
      await retryConversion(item.dataset_id, revision, submission.current.key);
      submission.current = null;
      refresh();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "重试失败，请刷新数据集。",
      );
    } finally {
      setBusy(false);
    }
  }
  return { retry, busy, error };
}
