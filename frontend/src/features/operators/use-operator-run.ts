/** 管理一次受理与只读轮询；网络失败保留原提交及幂等键。 */
"use client";

import { useEffect, useRef, useState } from "react";
import {
  pollOperatorTask,
  submitOperatorTask,
  type OperatorReceipt,
  type OperatorRunMode,
} from "../../adapters/operators/runs";
import { ApiError } from "../../adapters/shared/http";

/** 每次查询返回非终态后，等待 3 秒再读取原回执。 */
const receiptPollIntervalMs = 3000;

/** 判断是否还需查询后台状态。 */
export function isPending(receipt?: OperatorReceipt) {
  const state = receipt?.metadata.task_status;
  return !state || state === "PENDING" || state === "RUNNING";
}

/** 固定每次受理的用途，详情刷新只影响下一次新请求。 */
export function useOperatorRun(
  mode: OperatorRunMode,
  id: string,
  initialTask?: string,
) {
  const [task, setTask] = useState(initialTask);
  const [receiptMode, setReceiptMode] = useState(mode);
  const [receipt, setReceipt] = useState<OperatorReceipt>();
  const [responseJSON, setResponseJSON] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [refresh, setRefresh] = useState(0);
  const [unconfirmed, setUnconfirmed] = useState(false);
  const attempt = useRef<{
    payload: string;
    confirm: boolean;
    key: string;
    mode: OperatorRunMode;
  }>(null);
  const sending = useRef(false);

  useEffect(() => {
    if (!task) return;
    const controller = new AbortController();
    let timeout: ReturnType<typeof setTimeout> | undefined;

    /** 只有查询成功且任务未结束时继续查询。 */
    async function poll() {
      if (!task) return;
      try {
        const { receipt: next, responseJSON } = await pollOperatorTask(
          receiptMode,
          { operator_id: id },
          task,
          controller.signal,
        );
        if (controller.signal.aborted) return;
        setReceipt(next);
        setResponseJSON(responseJSON);
        setError("");
        if (isPending(next)) timeout = setTimeout(poll, receiptPollIntervalMs);
      } catch (err) {
        if (controller.signal.aborted) return;
        setError(err instanceof Error ? err.message : "查询失败，请重试。");
      }
    }

    void poll();
    return () => {
      controller.abort();
      clearTimeout(timeout);
    };
  }, [id, receiptMode, task, refresh]);

  /** 封装一次新提交，原始业务数据不经过浏览器重编码。 */
  async function submit(data: string, confirm: boolean) {
    if (sending.current || task || attempt.current) return;
    const payload =
      '{"operator_id":' + JSON.stringify(id) + ',"data":' + data + "}";
    attempt.current = {
      payload,
      confirm: mode === "test" && confirm,
      key: crypto.randomUUID(),
      mode,
    };
    await retrySubmit();
  }

  /** 重试只使用原用途、正文及幂等键，避免创建新的外发。 */
  async function retrySubmit() {
    const current = attempt.current;
    if (!current || sending.current || task) return;
    sending.current = true;
    setBusy(true);
    setError("");
    try {
      const accepted = await submitOperatorTask(
        current.mode,
        current.payload,
        current.confirm,
        current.key,
      );
      setReceipt(accepted);
      setReceiptMode(current.mode);
      setTask(accepted.metadata.task_id);
      const url = new URL(window.location.href);
      url.searchParams.set("task", accepted.metadata.task_id);
      url.searchParams.set("mode", current.mode);
      window.history.replaceState(null, "", url);
      attempt.current = null;
      setUnconfirmed(false);
    } catch (err) {
      // 只有明确拒绝才允许修改参数并创建新的提交。
      const rejected =
        err instanceof ApiError &&
        [400, 401, 403, 404, 413, 422].includes(err.status);
      if (rejected) attempt.current = null;
      setUnconfirmed(!rejected);
      setError(err instanceof Error ? err.message : "未确认任务受理，请重试。");
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  /** 修改草稿后清除上次明确的受理拒绝。 */
  function clearSubmitError() {
    if (!task && !attempt.current) setError("");
  }

  /** 清除当前回执链接，开始编辑新任务。 */
  function clearReceiptLink() {
    const url = new URL(window.location.href);
    if (url.searchParams.get("task") === task) {
      url.searchParams.delete("task");
      url.searchParams.delete("mode");
      window.history.replaceState(null, "", url);
    }
  }

  /** 手动继续查询原任务。 */
  function retryPoll() {
    setError("");
    setRefresh((value) => value + 1);
  }

  return {
    task,
    receipt,
    responseJSON,
    mode: receiptMode,
    busy,
    error,
    unconfirmed,
    submit,
    retrySubmit,
    clearSubmitError,
    clearReceiptLink,
    retryPoll,
  };
}
