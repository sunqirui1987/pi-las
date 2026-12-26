"use client";

import { useCallback, useEffect, useState } from "react";

/** 读取数据并取消旧请求，避免搜索或切换详情时应用迟到响应。 */
export function useResource<T>(load: (signal: AbortSignal) => Promise<T>) {
  const [state, setState] = useState<{
    load: typeof load;
    value?: T;
    error?: string;
  }>();
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal).then(
      (value) => {
        if (!controller.signal.aborted) setState({ load, value });
      },
      (error: unknown) => {
        if (controller.signal.aborted) return;
        setState((previous) => ({
          load,
          value: previous?.load === load ? previous.value : undefined,
          error: error instanceof Error ? error.message : "读取失败，请重试。",
        }));
      },
    );
    return () => controller.abort();
  }, [load, revision]);

  /** 刷新资源且保留当前内容，避免卸载仍在使用的弹窗。 */
  const refresh = useCallback(() => {
    setRevision((previous) => previous + 1);
  }, []);

  /** 清除上次结果，重新读取当前筛选条件。 */
  function retry() {
    setState(undefined);
    refresh();
  }

  const current = state?.load === load ? state : undefined;
  return {
    value: current?.value,
    error: current?.error,
    loading: !current,
    retry,
    refresh,
  };
}
