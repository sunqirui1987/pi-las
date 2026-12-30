/** 保存当前画布，使用服务端修订避免无提示覆盖。 */
import { useCallback, useRef, useState } from "react";
import {
  getNode,
  type FlowNode,
  type Graph,
  type StepBinding,
  type Workflow,
  type WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { clearDisconnectedPrimary } from "./flow-data";
import { useWorkflowSave } from "./use-workflow-save";
import { useCanvasHistory } from "./use-canvas-history";
import { useResource } from "../shared/use-resource";

/** 编辑状态与读写操作集中在同一个 Hook。 */
export function useWorkflowEditor(initial: Workflow) {
  const [name, setName] = useState(initial.name);
  const history = useCanvasHistory(initial.graph);
  const { graph } = history;
  /** 连线、批量删除和属性更新共用清理规则，撤销时仍能恢复原来的主轨。 */
  function setGraph(next: Graph, merge = false) {
    history.change(clearDisconnectedPrimary(next), merge);
  }
  const save = useWorkflowSave(initial, name, graph);
  const parameterField = useRef("");
  const [selectedID, setSelected] = useState("");
  const selected = graph.nodes.find((node) => node.id === selectedID);
  const nodeID = selected?.ref?.node_id;
  const version = selected?.ref?.version;
  const loadNode = useCallback(
    (signal: AbortSignal) =>
      nodeID && version
        ? getNode(nodeID, version, signal)
        : Promise.resolve(undefined),
    [nodeID, version],
  );
  const nodeDetail = useResource(loadNode);

  /** 编辑器以同一份图状态显示节点参数和连线。 */
  function select(id: string) {
    parameterField.current = "";
    setSelected(id);
  }

  /** 插入精确版本；每个画布实例有自己的参数与布局。 */
  function insert(node: WorkNodeSummary, position: { x: number; y: number }) {
    if (graph.nodes.length >= 12) return;
    const id = "node_" + crypto.randomUUID();
    setGraph({
      ...graph,
      nodes: [
        ...graph.nodes,
        {
          id,
          ref: { node_id: node.node_id, version: node.version },
          ...position,
        },
      ],
    });
    parameterField.current = "";
  }

  /** 更新指定步骤，连续编辑同一个目标字段只占一个撤销记录。 */
  function binding(node: FlowNode, selection: StepBinding, target?: string) {
    const steps = [selection];
    const key =
      target === undefined ? "" : [node.id, selection.key, target].join(":");
    const merge = !!key && parameterField.current === key;
    parameterField.current = key;
    setGraph(
      {
        ...graph,
        nodes: graph.nodes.map((entry) =>
          entry.id === node.id ? { ...entry, steps } : entry,
        ),
      },
      merge,
    );
  }

  /** 删除节点时同时移除关联端口。 */
  function remove(id: string) {
    setGraph({
      ...graph,
      nodes: graph.nodes.filter((node) => node.id !== id),
      edges: graph.edges.filter((edge) => edge.from !== id && edge.to !== id),
    });
    select("");
  }

  /** 失焦后将下一次输入视为独立的撤销操作。 */
  function finishParameter() {
    parameterField.current = "";
  }

  return {
    ...history,
    finishParameter,
    ...save,
    name,
    setName,
    graph,
    setGraph,
    selectedID,
    selected,
    select,
    insert,
    binding,
    remove,
    nodeDetail,
  };
}
