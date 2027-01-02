/** 时间轴保存时更新当前云端清单，其他校对值随本次操作一并保存。 */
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

import { changeKey } from "./result-draft";

/** 校对操作只允许更改文本或删除一个输出。 */
export type ReviewDraft = {
  changes: Record<string, Correction>;
  busy: boolean;
  error: string;
  /** 将当前时间轴与已有校对合并为同一个云端版本。 */
  saveTimeline: (change: Correction, at: number) => Promise<boolean>;
  /** 从标注弹窗直接保存所有修改，刷新后恢复当前示范和时间。 */
  saveAnnotations: (episode: number, at: number) => Promise<boolean>;
  /** 清空修改时恢复原值。 */
  update: (
    episode: number,
    id: string,
    value: string | null | undefined,
    inputRevision?: string,
  ) => void;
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
  const [changes, setChanges] = useState<Record<string, Correction>>({});

  const draftRevision = useRef<string | undefined>(undefined);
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
  const count = Object.keys(changes).length;
  useEffect(() => {
    if (!count && !editing) {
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
  }, [count, editing]);

  /** 撤销时删除草稿，跨页操作不改变其他条目。 */
  function update(
    episode: number,
    field: string,
    value: string | null | undefined,
    inputRevision?: string,
  ) {
    setError("");

    setConfirmed(false);
    if (!count) {
      draftRevision.current = revision;
    }
    setChanges((prev) => {
      const next = { ...prev };
      const key = changeKey(episode, field);
      if (value === undefined) {
        delete next[key];
      } else if (value === null) {
        next[key] = { episode, id: field, remove: true };
      } else {
        next[key] = {
          episode,
          id: field,
          text: value,
          input_revision: inputRevision,
        };
      }
      return next;
    });
  }

  /** 重试同一份草稿复用幂等键，完成后重读云端清单。 */
  async function save(
    change?: Correction,
    at?: number,
    episode = change?.episode,
  ) {
    if (busy || (!change && !count)) {
      return false;
    }
    const next = { ...changes };
    if (change) {
      next[changeKey(change.episode, change.id)] = change;
    }
    const values = Object.values(next);
    const base = count ? draftRevision.current : revision;
    if (base === undefined || base !== revision) {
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
      setChanges({});
      setSaved(undefined);
      setConfirmed(true);
      quality.refresh();
      onSaved(episode, at);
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
    if (!chosen || busy || count || editing) {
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
    draft: {
      changes,
      busy,
      update,
      saveTimeline: save,
      saveAnnotations: (episode: number, at: number) =>
        save(undefined, at, episode),
      error,
    },
    count,
    quality,
    confirmed,
    error,
    save,
  };
}
