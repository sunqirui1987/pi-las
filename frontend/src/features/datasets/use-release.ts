/** 区分写入、只读进度和下载，重试不创建新的逻辑提交。 */
import { useEffect, useState, useRef } from "react";
import {
  freezeRelease,
  readRelease,
  downloadRelease,
  type Release,
  type Review,
  reviewRelease,
} from "../../adapters/datasets/release";

/** 每次读取结束后再安排下次轮询；卸载或主动刷新时中断旧请求。 */
export function useRelease(id: string) {
  const [revision, setRevision] = useState(0);
  const [view, setView] = useState<Release>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const key = useRef("");
  useEffect(() => {
    const controller = new AbortController();
    let timer: number | undefined;
    /** 终态和错误停止轮询，只有用户主动刷新才继续。 */
    async function poll() {
      try {
        const result = await readRelease(id, controller.signal);
        if (controller.signal.aborted) {
          return;
        }
        setView(result);
        if (result.status === "RUNNING" || result.status === "QUEUED") {
          timer = window.setTimeout(poll, 1000);
        }
      } catch (failure) {
        if (!controller.signal.aborted) {
          setError(
            failure instanceof Error ? failure.message : "进度暂不可用。",
          );
        }
      }
    }
    void poll();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [id, revision]);
  /** 重读权威状态，不自动重放写操作。 */
  function refresh() {
    setError("");
    setView(undefined);
    setRevision((n) => n + 1);
  }
  /** 按已确认的状态冻结或下载，保留失败重试入口。 */
  async function submit() {
    if (busy || !view?.sha256) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (view.status === "READY") {
        key.current ||= crypto.randomUUID();
        await freezeRelease(id, view.sha256, key.current);
        refresh();
      } else if (view.status === "FROZEN") {
        const blob = await downloadRelease(id);
        const link = document.createElement("a");
        link.href = URL.createObjectURL(blob);
        link.download = "lerobot-v3-v1.tar";
        link.click();
        window.setTimeout(() => URL.revokeObjectURL(link.href), 30000);
      }
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "操作失败，请重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  const previous = useRef({ body: "", key: "" });
  /** 仅对完全相同的决定重用幂等键。 */
  async function review(form: Review) {
    if (busy || form.revision !== view?.revision) {
      return;
    }
    setBusy(true);
    setError("");
    try {
      const body = JSON.stringify(form);
      if (previous.current.body !== body) {
        previous.current = { body, key: crypto.randomUUID() };
      }
      await reviewRelease(id, form, previous.current.key);
      refresh();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "提交失败，请重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  return { view, busy, error, refresh, submit, review };
}
