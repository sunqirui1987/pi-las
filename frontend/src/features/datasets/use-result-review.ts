/** 只将当前示范的时间轴保存到云端。 */
import { useCallback, useEffect, useRef, useState } from "react";

import {
  deliverResult,
  resultTargets,
  type Delivery,
  saveReview,
  resultQuality,
  type Correction,
} from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";

/** 时间轴编辑会话与只读步骤详情互相独立。 */
export type ReviewDraft = {
  busy: boolean;
  error: string;
  saveTimeline: (change: Correction, at: number) => Promise<boolean>;
};

/** 将质量与存储信息和各条编辑状态绑定到单个不可变版本。 */
export function useResultReview(
  id: string,
  enabled: boolean,
  revision: string | undefined,
  /** 刷新同一链接上的预览与登记。 */
  onSaved: (episode?: number, time?: number) => void,
  editing: boolean,
  exporting: boolean,
) {
  const [confirmed, setConfirmed] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const [connection, setConnection] = useState("");
  const [saved, setSaved] = useState<Delivery>();
  const attempt = useRef<{ input: string; key: string }>(null);
  const targets = useResource(
    useCallback(
      (signal: AbortSignal) =>
        exporting ? resultTargets(signal) : Promise.resolve({ items: [] }),
      [exporting],
    ),
  );
  const chosen = connection || targets.value?.items[0]?.connection_id || "";
  const quality = useResource(
    useCallback(
      (signal: AbortSignal) =>
        enabled ? resultQuality(id, signal) : Promise.resolve(undefined),
      [enabled, id],
    ),
  );
  useEffect(() => {
    if (!editing) {
      return;
    }
    /** 关闭页面前提示未保存的人工调整。 */
    function warn(event: BeforeUnloadEvent) {
      event.preventDefault();
    }
    window.addEventListener("beforeunload", warn);
    /** 同源控制台路由切换也要保留离开确认，避免仅拦截刷新。 */
    function follow(event: MouseEvent) {
      if (
        event.defaultPrevented ||
        event.metaKey ||
        event.ctrlKey ||
        event.shiftKey ||
        event.altKey ||
        !(event.target instanceof Element)
      ) {
        return;
      }
      const link = event.target.closest("a");
      if (
        !link ||
        link.hasAttribute("download") ||
        link.target === "_blank" ||
        link.href === window.location.href
      ) {
        return;
      }
      if (!window.confirm("尚有未保存的修改，确定离开数据集？")) {
        event.preventDefault();
        event.stopPropagation();
      }
    }
    document.addEventListener("click", follow, true);
    return () => {
      document.removeEventListener("click", follow, true);
      window.removeEventListener("beforeunload", warn);
    };
  }, [editing]);

  /** 对同一时间轴修改复用幂等键，避免网络中断后重复保存。 */
  async function save(change: Correction, at: number) {
    if (busy) return false;
    const values = [change];
    const base = revision;
    if (base === undefined) {
      setError("数据集已更新，请刷新后重新校对。");
      return false;
    }
    const input = JSON.stringify([id, base, values]);
    if (attempt.current?.input !== input) {
      attempt.current = { input, key: crypto.randomUUID() };
    }
    setBusy(true);
    setError("");
    try {
      await saveReview(id, base, values, attempt.current.key);
      attempt.current = null;
      setSaved(undefined);
      setConfirmed(true);
      quality.refresh();
      onSaved(change.episode, at);
      return true;
    } catch (e) {
      setError(e instanceof Error ? e.message : "保存未确认，请重试。");
      return false;
    } finally {
      setBusy(false);
    }
  }
  /** 仅发送连接 ID，服务端固定目录并逐项校验。 */
  async function publish() {
    if (!chosen || busy || editing) {
      return;
    }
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
    chosen,
    choose,
    targets,
    publish,
    saved,
    draft: { busy, saveTimeline: save, error },
    quality,
    confirmed,
    error,
  };
}
