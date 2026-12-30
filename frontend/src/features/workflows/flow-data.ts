/** 画布操作只计算连线和运行选择，来源身份及修订由服务端按真实样本复核。 */
import type {
  FlowNode,
  Graph,
  FlowEdge,
  DataKind,
} from "../../adapters/workflows/workflows";

/** 数据节点在菜单、画布和属性中使用相同的中文名称。 */
export const dataNames = {
  input: "输入数据集",
  join: "合并标注",
  append: "追加数据集",
};

/** 输入和工作节点重名时按实例顺序区分，不把内部编号当作业务名称。 */
export function nodeLabel(graph: Graph, id: string) {
  if (id === "input") return "输入数据集";
  if (id === "output") return "输出数据集";
  const node = graph.nodes.find((n) => n.id === id);
  if (!node) return "未连接";
  const name = node.kind ? dataNames[node.kind] : node.name || "工作节点";
  const peers = graph.nodes.filter(
    (n) =>
      n.kind === node.kind && (n.kind || n.ref?.node_id === node.ref?.node_id),
  );
  if (node.kind === "input") return name + " " + (2 + peers.indexOf(node));
  return peers.length > 1 ? name + " " + (peers.indexOf(node) + 1) : name;
}

/** 逆向遍历所有入边。共享祖先只提供一次字段，遇到未完成的草稿也能终止。 */
export function ancestors(graph: Graph, target: string) {
  const ids = new Set<string>();
  const pending = [target];
  while (pending.length) {
    const next = pending.pop();
    for (const edge of graph.edges) {
      if (edge.to === next && !ids.has(edge.from)) {
        ids.add(edge.from);
        pending.push(edge.from);
      }
    }
  }
  return ids;
}

/** 局部运行只选择目标分支上的来源。全量提交包含所有输入，供预检定位孤立节点。 */
export function inputNodes(graph: Graph, target?: string) {
  const ids = [
    "input",
    ...graph.nodes.filter((n) => n.kind === "input").map((n) => n.id),
  ];
  if (!target) return ids;
  const scope = ancestors(graph, target);
  return ids.filter((id) => scope.has(id));
}

/** 根据当前运行范围构造固定输入和额外数据集的映射，撤销后不传递已删除节点。 */
export function runInputs(
  graph: Graph,
  selected: Record<string, string>,
  target?: string,
) {
  const ids = inputNodes(graph, target);
  const additional = ids.filter((id) => id !== "input");
  const inputs = additional.length
    ? Object.fromEntries(additional.map((id) => [id, selected[id] || ""]))
    : undefined;
  return {
    dataset_id: ids.includes("input") ? selected.input || "" : "",
    inputs,
  };
}

/** 已接入单路数据的工作节点允许一步插入合并或追加。 */
export const occupiedInput =
  "这个算子已有输入。可以先合并两路数据，或断开原连线。";

/** 删除端口时同步清除断开的主轨，避免保存悬空选择。 */
export function clearDisconnectedPrimary(graph: Graph): Graph {
  const connected = (source: string | undefined, target: string) =>
    graph.edges.some((edge) => edge.from === source && edge.to === target);
  return {
    ...graph,
    primary: connected(graph.primary, "output") ? graph.primary : undefined,
    nodes: graph.nodes.map((node) =>
      node.primary && !connected(node.primary, node.id)
        ? { ...node, primary: undefined }
        : node,
    ),
  };
}

/** 拖线和键盘连线共用规则。预览单独替换来源，不能参与数据流。 */
export function connectionError(graph: Graph, edge: FlowEdge) {
  if (graph.edges.some((e) => e.from === edge.from && e.to === edge.to))
    return "这两个端口已有连线。";
  const inputs = inputNodes(graph);
  if (edge.to === "preview") {
    return inputs.includes(edge.from) || edge.from === "output"
      ? ""
      : "请选择输入或输出数据集进行预览。";
  }
  if (
    edge.from === "output" ||
    edge.from === "preview" ||
    inputs.includes(edge.to)
  )
    return "请选择输出端口与输入端口。";
  if (edge.from === edge.to || ancestors(graph, edge.from).has(edge.to))
    return "工作流不能形成循环。";
  const target = graph.nodes.find((n) => n.id === edge.to);
  if (target && !target.kind && graph.edges.some((e) => e.to === edge.to))
    return occupiedInput;
  return "";
}

/** 将新旧两路同时接入合并卡，整个连线调整只产生一份撤销记录。 */
export function insertData(
  graph: Graph,
  kind: DataKind,
  id: string,
  position: { x: number; y: number },
  link?: FlowEdge,
): Graph {
  const node: FlowNode = { id, kind, ...position };
  const nodes = [...graph.nodes, node];
  if (!link) return { ...graph, nodes };
  const edges = graph.edges.map((e) =>
    e.to === link.to ? { from: e.from, to: id } : e,
  );
  return {
    ...graph,
    nodes,
    edges: [...edges, { from: link.from, to: id }, { from: id, to: link.to }],
  };
}

/** 将当前入边提前一位，保留其他目标的连线顺序。 */
export function moveEarlier(graph: Graph, id: string, index: number) {
  const edges = [...graph.edges];
  const incoming = edges.filter((e) => e.to === id);
  const a = edges.indexOf(incoming[index - 1]);
  const b = edges.indexOf(incoming[index]);
  if (a < 0 || b < 0) return graph;
  edges[a] = incoming[index];
  edges[b] = incoming[index - 1];
  return { ...graph, edges };
}
