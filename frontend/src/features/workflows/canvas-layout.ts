/** 单链布局只调整卡片坐标，端点由画布推导，不修改连线、参数或节点。 */
import type { Graph } from "../../adapters/workflows/workflows";

/** 统一端口和 React Flow 测量的尺寸。 */
export const cardSize = { width: 228, height: 106 };
const spacing = 310;

/** 多节点时让输出跟随最右侧卡片，保留输入和首个工作节点之间的插入位。 */
export function outputPosition(graph: Graph) {
  return {
    x: Math.max(2 * spacing, ...graph.nodes.map((node) => node.x + spacing)),
    y: 0,
  };
}

/** 从输入沿线排列，未接入主链的片段按连线排到下一行。 */
export function arrangeGraph(graph: Graph): Graph {
  const next = new Map(graph.edges.map((edge) => [edge.from, edge.to]));
  const incoming = new Set(next.values());
  const seen = new Set<string>();
  const positions = new Map<string, { x: number; y: number }>();
  const roots = graph.nodes
    .filter((node) => !incoming.has(node.id))
    .map((node) => node.id);
  let looseColumn = 1;
  for (const first of [next.get("input"), ...roots]) {
    let id = first;
    const connected = first === next.get("input");
    let column = connected ? 1 : looseColumn;
    const y = connected ? 0 : 180;
    while (id && id !== "output" && !seen.has(id)) {
      seen.add(id);
      positions.set(id, { x: column * spacing, y });
      column++;
      id = next.get(id);
    }
    if (!connected) looseColumn = column;
  }
  return {
    ...graph,
    nodes: graph.nodes.map((node) => ({ ...node, ...positions.get(node.id) })),
  };
}
