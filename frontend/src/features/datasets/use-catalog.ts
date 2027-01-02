/** 数据集目录与画布选择器共用游标历史，翻页只保留分页游标，不累计响应正文。 */
import { useState, useCallback } from "react";
import { listDatasets } from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";
import { converting } from "./use-conversion";
import { useTaskRefresh } from "../shared/use-task-refresh";

/** 切换条件时重置游标，轮询仅请求当前页。 */
export function useCatalog(initialKind = "all") {
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState(initialKind);
  const [history, setHistory] = useState<string[]>([]);
  const cursor = history.at(-1) ?? "";
  const load = useCallback(
    (signal: AbortSignal) => listDatasets(query, signal, cursor, kind),
    [query, cursor, kind],
  );
  const state = useResource(load);
  const rows = state.value?.items;
  const pending = Boolean(state.value?.pending || rows?.some(converting));
  useTaskRefresh(
    pending && !state.error ? state.value : undefined,
    state.refresh,
  );
  /** 搜索和切换来源均从首项开始。 */
  function filter(text: string, category: string) {
    setHistory([]);
    setQuery(text);
    setKind(category);
  }
  /** 只接受当前响应给出的下一页游标。 */
  function next() {
    const marker = state.value?.next;
    if (marker) {
      setHistory([...history, marker]);
    }
  }
  /** 第一个游标之前为首页。 */
  function previous() {
    setHistory(history.slice(0, -1));
  }
  return {
    ...state,
    pending,
    query,
    kind,
    filter,
    next,
    previous,
    page: history.length + 1,
    more: Boolean(state.value?.next),
  };
}
