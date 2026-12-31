/** 统一详情与工作流画布的录制分页、检索和选中状态。 */
import { useState, useCallback } from "react";
import { getDatasetPreview } from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";

/** 以数据集编号和页码加载预览，切页时清除仅在当前页有效的选择。 */
export function useSampleBrowser(id: string) {
  const [jump, setJump] = useState<number>();
  const [page, setPage] = useState(1);
  const [sampleID, setSampleID] = useState<string>();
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
    setQuery("");
    setSampleID(undefined);
    setJump(undefined);
    setPage(next);
  }

  /** 手工选择后取消校对定位。 */
  function select(value: string) {
    setJump(undefined);
    setSampleID(value);
  }
  return {
    preview,
    loading,
    error,
    retry,
    sample,
    query,
    setQuery,
    select,
    changePage,
    jump,
    setJump,
  };
}
