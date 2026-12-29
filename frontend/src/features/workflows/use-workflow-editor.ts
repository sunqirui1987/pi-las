/** 保存当前画布，使用服务端修订避免无提示覆盖。 */
import { useCallback, useRef, useState } from "react";
import {
  getNode,
  type FlowNode,
  type Graph,
  type InputBinding,
  type Workflow,
  type WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { useWorkflowSave } from "./use-workflow-save";
import { useCanvasHistory } from "./use-canvas-history";
import { useResource } from "../shared/use-resource";

/** 编辑状态与读写操作集中在同一个 Hook。 */
export function useWorkflowEditor(initial: Workflow) {
  const [name, setName] = useState(initial.name);
  const history = useCanvasHistory(initial.graph);
  const { graph, change: setGraph } = history;
  const save = useWorkflowSave(initial, name, graph);
  const parameterField = useRef("");
  const [selectedID, setSelected] = useState("");
  const selected = graph.nodes.find((node) => node.id === selectedID);
  const nodeID = selected?.ref.node_id;
  const version = selected?.ref.version;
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

  /** 改变所选实例的参数，不改代码声明的版本。 */
  function parameter(node: FlowNode, field: string, value: string) {
    const key = node.id + ":" + field;
    const merge = parameterField.current === key;
    parameterField.current = key;
    setGraph(
      {
        ...graph,
        nodes: graph.nodes.map((entry) =>
          entry.id === node.id
            ? { ...entry, parameters: { ...entry.parameters, [field]: value } }
            : entry,
        ),
      },
      merge,
    );
  }

  /** 修改实例上的步骤输入，删除覆盖时恢复该版本的定义。 */
  function binding(node: FlowNode, field: string, value?: InputBinding) {
    const bindings = { ...node.bindings };
    if (value) bindings[field] = value;
    else delete bindings[field];
    const key = node.id + ":binding:" + field;
    const merge = value?.source === "literal" && parameterField.current === key;
    parameterField.current = value?.source === "literal" ? key : "";
    setGraph(
      {
        ...graph,
        nodes: graph.nodes.map((entry) =>
          entry.id === node.id ? { ...entry, bindings } : entry,
        ),
      },
      merge,
    );
  }

  /** 删除节点时同时移除关联端口。 */
  function remove(id: string) {
    setGraph({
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
    parameter,
    binding,
    remove,
    nodeDetail,
  };
}
