/** 计算局部视图中的依赖层级。排列不写入工作流或执行参数。 */
import type { XYPosition } from "@xyflow/react";
import type { Graph } from "../../adapters/workflows/drafts";
import { nodeOf } from "./graph-connections";

/** 上游优先排列；未接完的草稿仍显示所有节点。 */
export function arrangedPositions(
  graph: Graph,
  direction: "horizontal" | "vertical",
) {
  const remaining = new Map(graph.nodes.map((node) => [node.id, 0]));
  const children = new Map<string, string[]>();
  const depth = new Map<string, number>();
  for (const edge of graph.edges) {
    const source = nodeOf(edge.from);
    const target = nodeOf(edge.to);
    if (!remaining.has(source) || !remaining.has(target)) continue;
    remaining.set(target, (remaining.get(target) ?? 0) + 1);
    children.set(source, [...(children.get(source) ?? []), target]);
  }
  const order = [...remaining.entries()]
    .filter(([, count]) => count === 0)
    .map(([id]) => id);
  for (const id of order) {
    for (const target of children.get(id) ?? []) {
      depth.set(
        target,
        Math.max(depth.get(target) ?? 0, (depth.get(id) ?? 0) + 1),
      );
      const count = (remaining.get(target) ?? 0) - 1;
      remaining.set(target, count);
      if (count === 0) order.push(target);
    }
  }
  const slots = new Map<number, number>();
  const positions: [string, XYPosition][] = [];
  for (const node of graph.nodes) {
    const layer = depth.get(node.id) ?? 0;
    const slot = slots.get(layer) ?? 0;
    slots.set(layer, slot + 1);
    const column = direction === "horizontal" ? layer : slot;
    const row = direction === "horizontal" ? slot : layer;
    positions.push([node.id, { x: 90 + column * 330, y: 110 + row * 310 }]);
  }
  return Object.fromEntries(positions);
}
