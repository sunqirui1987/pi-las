/** 在当前浏览器记住每个工作流的坐标，布局故障不会阻塞草稿保存。 */
import { useEffect, useState } from "react";
import type { XYPosition } from "@xyflow/react";

/** 对浏览器返回的数据重新检查有限坐标。 */
function readPositions(key: string): Record<string, XYPosition> {
  try {
    const stored: unknown = JSON.parse(
      window.localStorage.getItem(key) ?? "{}",
    );
    if (!stored || typeof stored !== "object" || Array.isArray(stored))
      return {};
    const entries = Object.entries(stored).slice(0, 128);
    return Object.fromEntries(
      entries.filter(
        ([id, point]) =>
          /^[A-Za-z0-9_-]{1,64}$/.test(id) &&
          point &&
          Number.isFinite(point.x) &&
          Number.isFinite(point.y),
      ),
    );
  } catch {
    return {};
  }
}

/** 拖动过程只更新内存；结束时保存当前节点的坐标。 */
export function useCanvasLayout(canvasId: string) {
  const key = "pilas:canvas-layout:" + canvasId;
  const [positions, setPositions] = useState<Record<string, XYPosition>>({});
  const [ready, setReady] = useState(false);
  const [retained, setRetained] = useState(true);
  useEffect(() => {
    setPositions(readPositions(key));
    setReady(true);
  }, [key]);

  /** 只持久化图中仍存在的节点，避免已删除节点占用布局记录。 */
  function commitPositions(next: Record<string, XYPosition>) {
    setPositions(next);
    try {
      window.localStorage.setItem(key, JSON.stringify(next));
      setRetained(true);
    } catch {
      setRetained(false);
    }
  }
  return { positions, setPositions, commitPositions, ready, retained };
}
