"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  publishDraft,
  readDraft,
  renameWorkflow,
  saveDraft,
  type Draft,
  type Graph,
} from "../../adapters/workflows/drafts";
import { ApiError } from "../../adapters/shared/http";

/** 一次提交保存其原始基准、图和幂等键，网络失败时完整复用。 */
interface SaveAttempt {
  revision: number;
  graph: Graph;
  key: string;
}

/** 将本地业务图与服务端确认修订分开，同一时刻只提交一份草稿。 */
export function useDraftEditor(id: string) {
  const [confirmed, setConfirmed] = useState<Draft>();
  const [graph, setGraph] = useState<Graph>();
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [publishing, setPublishing] = useState(false);
  const [applying, setApplying] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const renameAttempt = useRef<{ name: string; key: string }>(null);
  const [error, setError] = useState("");
  const [publishError, setPublishError] = useState("");
  const [loadError, setLoadError] = useState("");
  const [conflict, setConflict] = useState(false);
  const [loadCount, setLoadCount] = useState(0);
  const pending = useRef<SaveAttempt>(null);
  const release = useRef<{ revision: number; key: string }>(null);
  const busy = useRef(false);
  const dirty = !!graph && !!confirmed && graph !== confirmed.graph;

  useEffect(() => {
    const controller = new AbortController();
    readDraft(id, controller.signal)
      .then((draft) => {
        if (controller.signal.aborted) return;
        // 只有取回新修订后，才丢弃旧的提交基准与本地图。
        pending.current = null;
        release.current = null;
        setConfirmed(draft);
        setGraph(draft.graph);
        setConflict(false);
        setError("");
        setPublishError("");
      })
      .catch((failure: Error) => {
        if (!controller.signal.aborted) setLoadError(failure.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [id, loadCount]);

  /** 提交一个快照；迟到响应只推进修订，不能覆盖请求期间的本地编辑。 */
  const flush = useCallback(async () => {
    if (
      !confirmed ||
      !graph ||
      busy.current ||
      loading ||
      conflict ||
      (!dirty && !pending.current)
    )
      return;
    busy.current = true;
    const attempt = pending.current ?? {
      revision: confirmed.revision,
      graph,
      key: crypto.randomUUID(),
    };
    pending.current = attempt;
    setSaving(true);
    setError("");
    try {
      const updated = await saveDraft(
        id,
        attempt.revision,
        attempt.graph,
        attempt.key,
      );
      setConfirmed(updated);
      setGraph((local) => (local === attempt.graph ? updated.graph : local));
      pending.current = null;
    } catch (failure) {
      if (failure instanceof ApiError) {
        if (failure.status === 409) setConflict(true);
        if (failure.status < 500) pending.current = null;
      }
      setError(failure instanceof Error ? failure.message : "草稿保存失败。");
    } finally {
      busy.current = false;
      setSaving(false);
    }
  }, [confirmed, conflict, dirty, graph, id, loading]);

  useEffect(() => {
    if (!dirty || error || saving || publishing || renaming || loading) return;
    const timer = window.setTimeout(() => void flush(), 500);
    return () => window.clearTimeout(timer);
  }, [dirty, error, flush, loading, publishing, renaming, saving]);

  useEffect(() => {
    if (!dirty) return;
    /** 浏览器整页离开时提醒尚未确认的改动。 */
    function preventExit(event: BeforeUnloadEvent) {
      event.preventDefault();
    }
    window.addEventListener("beforeunload", preventExit);
    return () => window.removeEventListener("beforeunload", preventExit);
  }, [dirty]);

  /** 仅在用户明确选择后重新加载服务端图。 */
  function reload() {
    if (busy.current) return;
    setLoadError("");
    setLoading(true);
    setLoadCount((value) => value + 1);
  }

  /** 固化服务端确认修订，并对同一次失败发布复用原键。 */
  async function publish() {
    if (!confirmed || dirty || busy.current || loading || conflict) return;
    busy.current = true;
    setPublishing(true);
    setPublishError("");
    if (release.current?.revision !== confirmed.revision) {
      release.current = {
        revision: confirmed.revision,
        key: crypto.randomUUID(),
      };
    }
    try {
      const result = await publishDraft(
        id,
        confirmed.revision,
        release.current.key,
      );
      setConfirmed(
        (current) => current && { ...current, latest_version: result.version },
      );
      // 一次发布确认成功后，下次显式点击创建另一个版本。
      release.current = null;
    } catch (failure) {
      if (failure instanceof ApiError && failure.status === 409)
        setConflict(true);
      setPublishError(
        failure instanceof Error ? failure.message : "版本保存失败。",
      );
    } finally {
      busy.current = false;
      setPublishing(false);
    }
  }

  /** 与手动保存共用提交锁；只在干净的基准稿上接收助手结果。 */
  async function applyCandidate(
    revision: number,
    submit: () => Promise<Draft>,
  ) {
    if (
      !confirmed ||
      confirmed.revision !== revision ||
      dirty ||
      busy.current ||
      pending.current ||
      loading ||
      conflict
    ) {
      throw new Error("请先保存当前草稿，并基于最新修订重新生成建议。");
    }
    busy.current = true;
    setApplying(true);
    try {
      const updated = await submit();
      setConfirmed(updated);
      setGraph((local) => (local === confirmed.graph ? updated.graph : local));
    } finally {
      busy.current = false;
      setApplying(false);
    }
  }

  /** 等待当前图写入结束后更新名称；只合并名称，不替换本地草稿。 */
  async function rename(name: string) {
    if (busy.current || loading) throw new Error("草稿正在保存，请稍后重试。");
    busy.current = true;
    setRenaming(true);
    if (renameAttempt.current?.name !== name) {
      renameAttempt.current = { name, key: crypto.randomUUID() };
    }
    try {
      const updated = await renameWorkflow(id, name, renameAttempt.current.key);
      renameAttempt.current = null;
      setConfirmed((current) => current && { ...current, name: updated.name });
    } finally {
      busy.current = false;
      setRenaming(false);
    }
  }

  return {
    confirmed,
    graph,
    setGraph,
    dirty,
    error,
    loadError,
    publishError,
    conflict,
    loading,
    saving,
    publishing,
    applying,
    applyCandidate,
    rename,
    renaming,
    retry: flush,
    reload,
    publish,
  };
}
