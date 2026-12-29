/** 结果复核的草稿跨页保留，写入与导出分开，避免导出未保存的修改。 */
import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  deliverResult,
  resultTargets,
  saveReview,
  resultQuality,
  type Delivery,
  type Correction,
} from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";

import { changeKey } from "./result-draft";

/** 校对操作只允许更改文本或删除一个输出。 */
export type ReviewDraft = {
  changes: Record<string, Correction>;
  busy: boolean;
  /** 清空修改时恢复原值。 */
  update: (
    episode: number,
    id: string,
    value: string | null | undefined,
  ) => void;
};

/** 将质量与存储信息和各条编辑状态绑定到单个不可变版本。 */
export function useResultReview(id: string, enabled: boolean) {
  const router = useRouter();
  const [changes, setChanges] = useState<Record<string, Correction>>({});
  const [connection, setConnection] = useState("");
  const [name, setName] = useState("校对版 · " + id.slice(-8));
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState<Delivery>();
  const attempt = useRef<{ input: string; key: string }>(null);
  const targets = useResource(
    useCallback(
      (signal: AbortSignal) =>
        enabled ? resultTargets(signal) : Promise.resolve({ items: [] }),
      [enabled],
    ),
  );
  const quality = useResource(
    useCallback(
      (signal: AbortSignal) =>
        enabled ? resultQuality(id, signal) : Promise.resolve(undefined),
      [enabled, id],
    ),
  );
  const chosen = connection || targets.value?.items[0]?.connection_id || "";
  const count = Object.keys(changes).length;
  useEffect(() => {
    if (!count) return;
    /** 关闭页面前提示未保存的人工调整。 */
    function warn(event: BeforeUnloadEvent) {
      event.preventDefault();
    }
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [count]);

  /** 撤销时删除草稿，跨页操作不改变其他条目。 */
  function update(
    episode: number,
    field: string,
    value: string | null | undefined,
  ) {
    setError("");
    setSaved(undefined);
    setChanges((prev) => {
      const next = { ...prev };
      const key = changeKey(episode, field);
      if (value === undefined) delete next[key];
      else if (value === null) next[key] = { episode, id: field, remove: true };
      else next[key] = { episode, id: field, text: value };
      return next;
    });
  }

  /** 重试同一份草稿复用幂等键，完成后切换到新版本。 */
  async function save() {
    if (busy || !count) return;
    setBusy(true);
    setError("");
    const values = Object.values(changes);
    const input = JSON.stringify([name, values]);
    if (attempt.current?.input !== input)
      attempt.current = { input, key: crypto.randomUUID() };
    try {
      const result = await saveReview(id, name, values, attempt.current.key);
      setChanges({});
      router.push("/datasets/" + encodeURIComponent(result.dataset_id));
    } catch (e) {
      setError(e instanceof Error ? e.message : "保存未确认，请重试。");
    } finally {
      setBusy(false);
    }
  }

  /** 仅发送连接 ID，服务端固定目录并逐项校验。 */
  async function publish() {
    if (!chosen || busy || count) return;
    setSaved(undefined);
    setError("");
    setBusy(true);
    try {
      setSaved(await deliverResult(id, chosen));
    } catch (e) {
      setError(e instanceof Error ? e.message : "导出未确认，请重新核验。");
    } finally {
      setBusy(false);
    }
  }

  /** 切换交付目标后清除原位置的成功回执。 */
  function choose(value: string) {
    setConnection(value);
    setSaved(undefined);
  }
  return {
    draft: { changes, busy, update },
    count,
    quality,
    targets,
    chosen,
    choose,
    name,
    setName,
    error,
    save,
    publish,
    saved,
  };
}
