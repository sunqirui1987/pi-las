/** 保存画布草稿，使用服务端修订避免无提示覆盖。 */
import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  getNode,
  saveFlow,
  type FlowNode,
  type Graph,
  type Workflow,
  type WorkNode,
  type WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { useCanvasHistory } from "./use-canvas-history";

/** 编辑状态与读写操作集中在同一个 Hook。 */
export function useWorkflowEditor(initial: Workflow) {
  const router = useRouter();
  const [item, setItem] = useState(initial);
  const [name, setName] = useState(initial.name);
  const history = useCanvasHistory(initial.graph);
  const { graph, change: setGraph } = history;
  const parameterField = useRef("");
  const [selectedID, setSelected] = useState("");
  const [details, setDetails] = useState<WorkNode>();
  const [nodeError, setNodeError] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const selected = graph.nodes.find((node) => node.id === selectedID);
  const nodeID = selected?.ref.node_id;
  const version = selected?.ref.version;
  useEffect(() => {
    if (!nodeID || !version) return;
    const controller = new AbortController();
    getNode(nodeID, version, controller.signal).then(
      (value) => {
        if (!controller.signal.aborted) setDetails(value);
      },
      (failure: Error) => {
        if (!controller.signal.aborted) setNodeError(failure.message);
      },
    );
    return () => controller.abort();
  }, [nodeID, version]);

  /** 编辑器以同一份图状态显示节点参数和连线。 */
  function select(id: string) {
    parameterField.current = "";
    setNodeError("");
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

  /** 改变所选实例的参数，不改节点库中的版本。 */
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

  /** 删除节点时同时移除关联端口。 */
  function remove(id: string) {
    setGraph({
      nodes: graph.nodes.filter((node) => node.id !== id),
      edges: graph.edges.filter((edge) => edge.from !== id && edge.to !== id),
    });
    select("");
  }

  /** 保存或发布后保留选中状态并更新页面草稿修订。 */
  async function save(publish: boolean) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const next = await saveFlow(
        item.workflow_id,
        name,
        item.revision ?? 0,
        graph,
        publish,
      );
      setItem({ ...next, execution_enabled: item.execution_enabled });
      setNotice(publish ? "已发布 v" + next.latest_version : "草稿已保存");
      if (!item.workflow_id) router.replace("/workflows/" + next.workflow_id);
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "保存失败，请重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  /** 失焦后将下一次输入视为独立的撤销操作。 */
  function finishParameter() {
    parameterField.current = "";
  }

  return {
    ...history,
    finishParameter,
    item,
    name,
    setName,
    graph,
    setGraph,
    selectedID,
    selected,
    select,
    insert,
    parameter,
    remove,
    save,
    busy,
    error,
    notice,
    nodeError,
    details:
      details?.node_id === nodeID && details?.version === version
        ? details
        : undefined,
  };
}
