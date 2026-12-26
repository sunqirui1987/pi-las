import type { Connection, Edge } from "@xyflow/react";
import type { Operator, Port } from "../../adapters/operators/catalog";
import type { Graph } from "../../adapters/workflows/drafts";

/** 从端口引用提取节点 ID，业务图的 ID 不允许包含点。 */
export function nodeOf(ref: string) {
  return ref.split(".", 1)[0];
}

/** 对界面新增连线做快速反馈；服务端依然执行完整图校验。 */
export function allowedConnection(
  graph: Graph,
  operators: Operator[],
  link: Connection | Edge,
) {
  const { source, target, sourceHandle, targetHandle } = link;
  if (!sourceHandle || !targetHandle || source === target) return false;
  if (graph.edges.some((edge) => edge.to === target + "." + targetHandle))
    return false;
  const from = definition(graph, operators, source);
  const to = definition(graph, operators, target);
  if (!from || !to || !allowsEvidenceLink(from, to)) return false;
  const output = from.outputs[sourceHandle];
  const input = to.inputs[targetHandle];
  if (!output || !input) return false;
  const mapping = graph.nodes.find((node) => node.id === target)?.field_mapping;
  if (!compatiblePorts(output, input, mapping)) return false;
  const remaining = [target];
  const visited = new Set<string>();
  while (remaining.length) {
    const node = remaining.pop();
    if (!node || visited.has(node)) continue;
    if (node === source) return false;
    visited.add(node);
    for (const edge of graph.edges) {
      if (nodeOf(edge.from) === node) remaining.push(nodeOf(edge.to));
    }
  }
  return true;
}

/** 内置抽帧与证据检查必须直连，其内部证据不作为公共数据集端口。 */
export function allowsEvidenceLink(from: Operator, to: Operator) {
  return (
    (from.operator_id === "pi.episode_video_evidence") ===
    (to.operator_id === "pi.episode_evidence_check")
  );
}

/** 检查类型、粒度和必需字段，供手动连线及下游推荐共同使用。 */
export function compatiblePorts(
  output: Port,
  input: Port,
  mapping?: Record<string, string>,
) {
  return (
    output.data_type === input.data_type &&
    output.unit === input.unit &&
    (input.fields ?? []).every((field) =>
      (output.fields ?? []).includes(mapping?.[field] || field),
    )
  );
}

/** 在公开目录中匹配节点声明的确切版本。 */
export function definition(graph: Graph, operators: Operator[], id: string) {
  const node = graph.nodes.find((item) => item.id === id);
  return operators.find(
    (item) =>
      item.operator_id === node?.operator_id && item.version === node.version,
  );
}
