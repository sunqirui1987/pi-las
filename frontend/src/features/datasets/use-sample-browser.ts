/** 统一详情与工作流画布的录制分页、检索和选中状态。 */
import { useState, useCallback } from "react";
import { getDatasetPreview } from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";

/** 以数据集编号和页码加载预览，切页时清除仅在当前页有效的选择。 */
export function useSampleBrowser(id: string) {
  // 打开定位链接时只读取示范序号和秒数，刷新仍能定位，链接不携带标注正文。
  const [focus, setFocus] = useState(() => {
    if (typeof window === "undefined") {
      return;
    }
    const params = new URLSearchParams(window.location.search);
    const episode = Number(params.get("episode"));
    const time = Number(params.get("at"));
    if (
      params.has("episode") &&
      Number.isSafeInteger(episode) &&
      episode >= 0 &&
      Number.isFinite(time) &&
      time >= 0
    ) {
      return { episode, time };
    }
  });
  const [jump, setJump] = useState<number | undefined>(focus?.episode);
  const [page, setPage] = useState(() =>
    focus ? Math.floor(focus.episode / 20) + 1 : 1,
  );
  const [sampleID, setSampleID] = useState<string>();
  const [stepsOpen, setStepsOpen] = useState(false);
  const [query, setQuery] = useState("");
  const load = useCallback(
    (signal: AbortSignal) => getDatasetPreview(id, page, signal),
    [id, page],
  );
  const { value: preview, loading, error, retry } = useResource(load);
  const sample =
    preview?.samples.find((item) => item.episode.episode_index === jump) ??
    preview?.samples.find((item) => item.sample_id === sampleID) ??
    preview?.samples[0];

  /** 翻页清除本页筛选，默认打开新页的第一条录制。 */
  function changePage(next: number) {
    setStepsOpen(false);
    setQuery("");
    setSampleID(undefined);
    setJump(undefined);
    setPage(next);
  }

  /** 手工选择后取消校对定位。 */
  function select(value: string, steps = false) {
    setStepsOpen(steps);
    setJump(undefined);
    setSampleID(value);
  }
  /** 清除旧预览并在原链接恢复保存位置，标注始终从服务端重读。 */
  function reload(episode?: number, time = 0) {
    if (episode !== undefined) {
      setFocus({ episode, time });
      setJump(episode);
    }
    retry();
  }
  return {
    reload,
    initialTime:
      sample && focus?.episode === sample.episode.episode_index
        ? focus?.time
        : undefined,
    preview,
    loading,
    error,
    retry,
    sample,
    query,
    setQuery,
    select,
    stepsOpen,
    closeSteps: () => setStepsOpen(false),
    changePage,
    jump,
    setJump,
  };
}
