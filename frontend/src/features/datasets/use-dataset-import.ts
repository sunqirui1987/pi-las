/** 管理新增数据集的提交与重试，不触发运行。 */
import { useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  bindDatasetDirectory,
  createDatasetTarget,
  importDirectory,
  type DatasetTarget,
  type DirectoryBinding,
  type DirectoryImport,
} from "../../adapters/datasets/datasets";

/** 每个操作只带与自身用途有关的数据。 */
type DatasetSubmission =
  | { mode: "directory"; input: DirectoryImport }
  | { mode: "binding"; id: string; input: DirectoryBinding }
  | { mode: "target"; input: DatasetTarget };

/** 转交适配器处理具体请求，统一返回登记标识。 */
function createDataset(submission: DatasetSubmission, key: string) {
  switch (submission.mode) {
    case "directory":
      return importDirectory(submission.input, key);
    case "binding":
      return bindDatasetDirectory(submission.id, submission.input, key);
    case "target":
      return createDatasetTarget(submission.input, key);
  }
}

/** 重试保留同一幂等键，表单变化后才换键。 */
export function useDatasetImport(onBound?: () => void) {
  const router = useRouter();
  const active = useRef(false);
  const key = useRef("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  /** 已编辑的表单不沿用上一次请求。 */
  function reset() {
    key.current = "";
    setError("");
  }

  /** 新增成功直接进入数据集详情，失败保留选择。 */
  async function submit(submission: DatasetSubmission) {
    if (active.current) return;
    active.current = true;
    setBusy(true);
    setError("");
    try {
      key.current ||= crypto.randomUUID();
      const item = await createDataset(submission, key.current);
      if (submission.mode === "binding") onBound?.();
      else router.push("/datasets/" + encodeURIComponent(item.dataset_id));
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "新增失败，请重试。",
      );
      active.current = false;
      setBusy(false);
    }
  }

  return { busy, error, reset, submit };
}
