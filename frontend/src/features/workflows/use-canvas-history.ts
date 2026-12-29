/** 管理画布编辑历史；移动或连线各自只占用一条撤销记录。 */
import { useState } from "react";
import type { Graph } from "../../adapters/workflows/workflows";

/** 撤销栈保留在当前页面；编辑器只持久化当前画布。 */
export function useCanvasHistory(initial: Graph) {
  const [state, setState] = useState({
    graph: initial,
    past: [] as Graph[],
    future: [] as Graph[],
  });

  /** 记录一次编辑，丢弃此前已撤销的后续操作。 */
  function change(graph: Graph, merge = false) {
    setState((current) => ({
      graph,
      past: merge ? current.past : [...current.past.slice(-39), current.graph],
      future: [],
    }));
  }

  /** 回到上一份画布。 */
  function undo() {
    setState((current) => {
      const graph = current.past.at(-1);
      if (!graph) return current;
      return {
        graph,
        past: current.past.slice(0, -1),
        future: [current.graph, ...current.future],
      };
    });
  }

  /** 恢复刚撤销的画布。 */
  function redo() {
    setState((current) => {
      const [graph, ...future] = current.future;
      if (!graph) return current;
      return { graph, past: [...current.past, current.graph], future };
    });
  }

  return {
    graph: state.graph,
    change,
    undo,
    redo,
    canUndo: !!state.past.length,
    canRedo: !!state.future.length,
  };
}
