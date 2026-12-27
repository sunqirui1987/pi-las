/** 管理完整数据集算子测试的提交和只读轮询。 */
"use client";

import { useEffect, useRef, useState } from "react";
import {
  getOperatorRun,
  submitOperatorRun,
  type OperatorRun,
  type OperatorRunInput,
} from "../../adapters/admin/operator-runs";
import { ApiError, type ApiProblem } from "../../adapters/shared/http";

/** 排队和执行中的回执需要继续查询。 */
function isActive(run?: OperatorRun) {
  return run?.status !== "SUCCEEDED" && run?.status !== "FAILED";
}

/** 传输失败没有回执；HTTP 错误则保留服务端提供的排查编号。 */
function diagnose(failure: unknown, fallback: string): ApiProblem {
  if (failure instanceof ApiError) {
    return { ...failure.problem, message: failure.message };
  }
  return { message: fallback };
}

/** 同一提交失败时保留幂等键，受理后只按运行编号查询。 */
export function useOperatorRun(
  id: string,
  version: string,
  initialRun?: string,
) {
  const [runID, setRunID] = useState(initialRun);
  const [result, setResult] = useState<OperatorRun>();
  const [pollError, setPollError] = useState<ApiProblem>();
  const [submitError, setSubmitError] = useState<ApiProblem>();
  const [busy, setBusy] = useState(false);
  const sending = useRef(false);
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
        setPollError(diagnose(failure, "未能连接控制台，请重新读取状态。"));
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
    if (sending.current || runID) return;
    sending.current = true;
    setBusy(true);
    setSubmitError(undefined);
    try {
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
      url.searchParams.set("run", next.run_id);
      window.history.replaceState(null, "", url);
      setRunID(next.run_id);
      setPollError(undefined);
      setResult(next);
    } catch (failure) {
      setSubmitError(
        diagnose(
          failure,
          "未收到提交回执。可用当前选择再次提交，系统会复用本次请求。",
        ),
      );
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  /** 返回新测试表单并清除当前页面的 TEST 回执编号。 */
  function clear() {
    const url = new URL(window.location.href);
    url.searchParams.delete("run");
    window.history.replaceState(null, "", url);
    setRunID(undefined);
    setResult(undefined);
    setPollError(undefined);
  }

  return {
    runID,
    result,
    start,
    clear,
    busy,
    submitError,
    pollError,
    retry: () => setPollError(undefined),
  };
}
