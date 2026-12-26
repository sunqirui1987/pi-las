/** 记录本次编辑会话中的用户操作；历史操作仍走原草稿保存链。 */
import { useRef, useState } from "react";
import type { Graph } from "../../adapters/workflows/drafts";

/** 历史栈仅在本页存在，不以服务端回包记录新的用户操作。 */
export function useGraphHistory(
  graph: Graph | undefined,
  setGraph: (value: Graph) => void,
) {
  const [history, setHistory] = useState<{ past: Graph[]; future: Graph[] }>({
    past: [],
    future: [],
  });
  const lastField = useRef("");

  /** 记录操作前的图；服务端已提交的候选可直接用它撤销。 */
  function record(previous: Graph) {
    setHistory(({ past }) => ({
      past: [...past.slice(-39), previous],
      future: [],
    }));
    lastField.current = "";
  }

  /** 同一次字段编辑只在起点记录快照，让撤销恢复完整提示词。 */
  function edit(update: (graph: Graph) => Graph, field = "") {
    if (!graph) return;
    const next = update(graph);
    if (next === graph) return;
    if (!field || lastField.current !== field) {
      record(graph);
    }
    lastField.current = field;
    setGraph(next);
  }

  /** 撤销一次手工操作，使用当前服务端修订重新保存。 */
  function undo() {
    const previous = history.past.at(-1);
    if (!graph || !previous) return;
    lastField.current = "";
    setHistory({
      past: history.past.slice(0, -1),
      future: [graph, ...history.future],
    });
    setGraph(previous);
  }

  /** 重做上一次撤销，有新编辑后重做栈将被清空。 */
  function redo() {
    const next = history.future[0];
    if (!graph || !next) return;
    lastField.current = "";
    setHistory({
      past: [...history.past, graph],
      future: history.future.slice(1),
    });
    setGraph(next);
  }

  /** 结束一次连续字段输入；换选区或失焦后独立记录下一次操作。 */
  function finishField() {
    lastField.current = "";
  }

  /** 重新读取远端图时清理旧版本的手工历史。 */
  function clear() {
    finishField();
    setHistory({ past: [], future: [] });
  }

  return {
    edit,
    record,
    undo,
    redo,
    finishField,
    clear,
    canUndo: history.past.length > 0,
    canRedo: history.future.length > 0,
  };
}
