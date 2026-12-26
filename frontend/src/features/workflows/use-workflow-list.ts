/** 管理共享工作流列表和新建、改名、删除操作的提交状态。 */
"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  createDraft,
  deleteWorkflow,
  listDrafts,
  renameWorkflow,
  type Draft,
} from "../../adapters/workflows/drafts";

/** 管理列表和工作流写入；失败重试时相同输入沿用原幂等键。 */
export function useWorkflowList() {
  const router = useRouter();
  const [items, setItems] = useState<Draft[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [createError, setCreateError] = useState("");
  const [creating, setCreating] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const submission = useRef<{ name: string; key: string }>(null);
  const inFlight = useRef(false);
  const renameAttempt = useRef<{ id: string; name: string; key: string }>(null);
  const deleteAttempt = useRef<{ id: string; key: string }>(null);

  useEffect(() => {
    const controller = new AbortController();
    listDrafts(controller.signal)
      .then((drafts) => {
        if (!controller.signal.aborted) setItems(drafts);
      })
      .catch((failure: Error) => {
        if (!controller.signal.aborted) setError(failure.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [attempt]);

  /** 重新读取工作流列表。 */
  function retry() {
    setLoading(true);
    setError("");
    setAttempt((value) => value + 1);
  }

  /** 成功返回新标识后打开编辑器，失败时保留填写内容。 */
  async function create(name: string) {
    if (inFlight.current) return;
    inFlight.current = true;
    setCreateError("");
    setCreating(true);
    if (submission.current?.name !== name) {
      submission.current = { name, key: crypto.randomUUID() };
    }
    try {
      const draft = await createDraft(name, submission.current.key);
      router.push("/workflows/" + encodeURIComponent(draft.workflow_id));
    } catch (failure) {
      setCreateError(failure instanceof Error ? failure.message : "创建失败。");
      inFlight.current = false;
      setCreating(false);
    }
  }

  /** 保存名称后更新对应行，并重新读取服务端排序。 */
  async function rename(id: string, name: string) {
    if (
      renameAttempt.current?.id !== id ||
      renameAttempt.current.name !== name
    ) {
      renameAttempt.current = { id, name, key: crypto.randomUUID() };
    }
    const updated = await renameWorkflow(id, name, renameAttempt.current.key);
    renameAttempt.current = null;
    setItems((current) =>
      current.map((item) =>
        item.workflow_id === id ? { ...item, name: updated.name } : item,
      ),
    );
    retry();
  }

  /** 收到确认回执后按 ID 移除行，再同步列表。 */
  async function remove(id: string) {
    if (deleteAttempt.current?.id !== id) {
      deleteAttempt.current = { id, key: crypto.randomUUID() };
    }
    await deleteWorkflow(id, deleteAttempt.current.key);
    deleteAttempt.current = null;
    setItems((current) => current.filter((item) => item.workflow_id !== id));
    retry();
  }

  return {
    items,
    loading,
    error,
    retry,
    create,
    creating,
    createError,
    rename,
    remove,
  };
}
