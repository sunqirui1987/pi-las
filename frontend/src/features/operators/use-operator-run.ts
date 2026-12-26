/** 管理普通 API 算子完整数据集测试的提交和只读轮询。 */
"use client";

import { useEffect, useRef, useState } from "react";
import {
  getOperatorRun,
  submitOperatorRun,
  type OperatorRun,
  type OperatorRunInput,
} from "../../adapters/admin/operator-runs";
import { useTask } from "../shared/use-task";

/** 排队和执行中的回执需要继续查询。 */
function isActive(run?: OperatorRun) {
  return run?.status !== "SUCCEEDED" && run?.status !== "FAILED";
}

/** 同一提交失败时保留幂等键，受理后只按运行编号查询。 */
export function useOperatorRun(
  id: string,
  version: string,
  initialRun?: string,
) {
  const [runID, setRunID] = useState(initialRun);
  const [result, setResult] = useState<OperatorRun>();
  const [pollError, setPollError] = useState("");
  const task = useTask();
  const pending = useRef<{ fingerprint: string; key: string }>(undefined);
  const active = Boolean(runID) && isActive(result);

  useEffect(() => {
    if (!runID || !active || pollError) return;
    const currentID = runID;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;

    /** 串行读取同一回执，失败后等待管理员主动重试。 */
    async function poll() {
      try {
        const next = await getOperatorRun(
          id,
          version,
          currentID,
          controller.signal,
        );
        if (controller.signal.aborted) return;
        setResult(next);
        if (isActive(next)) timer = setTimeout(() => void poll(), 1500);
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
  }, [active, id, pollError, runID, version]);

  /** 将管理员当前确认的完整数据集与目标作为一次逻辑提交。 */
  async function start(input: OperatorRunInput) {
    await task.run(async () => {
      const fingerprint = JSON.stringify(input);
      if (pending.current?.fingerprint !== fingerprint) {
        pending.current = { fingerprint, key: crypto.randomUUID() };
      }
      const next = await submitOperatorRun(
        id,
        version,
        input,
        pending.current.key,
      );
      pending.current = undefined;
      const url = new URL(window.location.href);
      url.searchParams.delete("test");
      url.searchParams.set("run", next.run_id);
      window.history.replaceState(null, "", url);
      setRunID(next.run_id);
      setPollError("");
      setResult(next);
    });
  }

  /** 返回新测试表单并清除当前页面的 TEST 回执编号。 */
  function clear() {
    const url = new URL(window.location.href);
    url.searchParams.delete("run");
    window.history.replaceState(null, "", url);
    setRunID(undefined);
    setResult(undefined);
    setPollError("");
  }

  return {
    runID,
    result,
    start,
    clear,
    busy: task.busy,
    error: task.error,
    pollError,
    retry: () => setPollError(""),
  };
}
