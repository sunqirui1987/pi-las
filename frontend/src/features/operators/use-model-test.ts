/** 版本详情管理独立测试的受理和恢复流程，状态不随弹窗关闭丢失。 */
"use client";

import { useEffect, useRef, useState } from "react";
import {
  getModelTest,
  submitModelTest,
  type ModelTest,
  type ModelTestSelection,
} from "../../adapters/admin/model-tests";
import { useTask } from "../shared/use-task";

/** 仅终态结束轮询，写回时结果还不能作为测试输入。 */
function isPending(result?: ModelTest) {
  return result?.status !== "SUCCEEDED" && result?.status !== "FAILED";
}

/** 管理独立测试受理与只读轮询；提交失败时同样本可复用原幂等键。 */
export function useModelTest(
  id: string,
  version: string,
  initialTest?: string,
) {
  const [testId, setTestId] = useState(initialTest);
  const [result, setResult] = useState<ModelTest>();
  const [pollError, setPollError] = useState("");
  const task = useTask();
  const pending = useRef<{ fingerprint: string; key: string }>(undefined);
  const active = Boolean(testId) && isPending(result);
  useEffect(() => {
    if (!testId || !active || pollError) return;
    const activeId = testId;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    /** 只为未结算测试安排下一次读取；切换详情时取消旧请求。 */
    async function poll() {
      try {
        const next = await getModelTest(
          id,
          version,
          activeId,
          controller.signal,
        );
        if (controller.signal.aborted) return;
        setResult(next);
        if (isPending(next)) {
          timer = setTimeout(() => void poll(), 1500);
        }
      } catch (failure) {
        if (controller.signal.aborted) return;
        setPollError(
          failure instanceof Error ? failure.message : "测试状态读取失败",
        );
      }
    }
    void poll();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [active, id, version, testId, pollError]);

  /** 同一逻辑提交在未确认受理时重用原键，已受理后才允许开启新测试。 */
  async function start(selection: ModelTestSelection) {
    await task.run(async () => {
      const fingerprint = JSON.stringify(selection);
      if (pending.current?.fingerprint !== fingerprint) {
        pending.current = { fingerprint, key: crypto.randomUUID() };
      }
      const next = await submitModelTest(
        id,
        version,
        selection,
        pending.current.key,
      );
      pending.current = undefined;
      const url = new URL(window.location.href);
      url.searchParams.set("test", next.test_id);
      window.history.replaceState(null, "", url);
      setTestId(next.test_id);
      setPollError("");
      setResult(next);
    });
  }

  /** 返回测试表单，清除不再需要的结果链接。 */
  function clear() {
    const url = new URL(window.location.href);
    url.searchParams.delete("test");
    window.history.replaceState(null, "", url);
    setTestId(undefined);
    setResult(undefined);
    setPollError("");
    task.clearError();
  }

  /** 重新读取同一条测试，不重放提交。 */
  function retry() {
    setPollError("");
  }

  return {
    testId,
    result,
    start,
    busy: task.busy,
    error: task.error,
    pollError,
    retry,
    clear,
  };
}
