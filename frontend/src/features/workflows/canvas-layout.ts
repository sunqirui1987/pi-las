/** 分支布局只调整卡片坐标，端点由画布推导，不修改连线、参数或节点。 */
import type { Graph, GraphPreview } from "../../adapters/workflows/workflows";

/** 统一端口和 React Flow 测量的尺寸。 */
export const cardSize = { width: 228, height: 106 };
/** 同层插入时为新卡保留一个常规列宽。 */
export const spacing = 310;

/** 多节点时让输出跟随最右侧卡片，保留输入和首个工作节点之间的插入位。 */
export function outputPosition(graph: { nodes: { x: number }[] }) {
  return {
    x: Math.max(2 * spacing, ...graph.nodes.map((node) => node.x + spacing)),
    y: 0,
  };
}

/** 同层分支分行排列，按全部后继计算深度。孤立卡片保留在单独一行。 */
export function arrangeGraph(graph: Graph): Graph {
  const depth = new Map([["input", 0]]);
  for (const node of graph.nodes) {
    if (node.kind === "input") {
      depth.set(node.id, 0);
    }
  }
  for (let pass = 0; pass < graph.nodes.length; pass++) {
    for (const e of graph.edges) {
      const d = depth.get(e.from);
      if (d !== undefined) {
        depth.set(e.to, Math.max(depth.get(e.to) ?? 0, d + 1));
      }
    }
  }
  const rows = new Map<number, number>([[0, 1]]);
  let loose = 0;
  const bottom = Math.max(
    1,
    ...graph.nodes.map(
      (n) =>
        graph.nodes.filter((other) => depth.get(other.id) === depth.get(n.id))
          .length,
    ),
  );
  const nodes = graph.nodes.map((n) => {
    const col = depth.get(n.id);
    if (col === undefined) {
      loose += 1;
      return { ...n, x: spacing * loose, y: bottom * 160 };
    }
    const row = rows.get(col) ?? 0;
    rows.set(col, row + 1);
    return { ...n, x: col * spacing, y: row * 160 };
  });
  return {
    ...graph,
    nodes,
    preview: graph.preview
      ? { x: outputPosition({ nodes }).x + spacing, y: 0 }
      : undefined,
  };
}

/** 缩略图在固定视口内等比居中，保持编辑器的端点位置和真实连线，留出菜单空间。 */
export function previewLayout(preview: GraphPreview) {
  const nodes = preview.nodes ?? [];
  const cards = [
    { id: "input", x: 0, y: 0 },
    ...nodes,
    ...(preview.preview ? [{ id: "preview", ...preview.preview }] : []),
    { id: "output", ...outputPosition({ nodes }) },
  ];
  const left = Math.min(...cards.map((card) => card.x));
  const top = Math.min(...cards.map((card) => card.y));
  const width =
    Math.max(...cards.map((card) => card.x)) - left + cardSize.width;
  const height =
    Math.max(...cards.map((card) => card.y)) - top + cardSize.height;
  const scale = Math.min(184 / width, 92 / height);
  const positions = cards.map(({ id, x, y }) => ({
    id,
    x: 120 + (x - left - width / 2) * scale,
    y: 76 + (y - top - height / 2) * scale,
  }));
  return {
    cards: positions,
    edges: preview.edges ?? [],
    width: cardSize.width * scale,
    height: cardSize.height * scale,
  };
}
