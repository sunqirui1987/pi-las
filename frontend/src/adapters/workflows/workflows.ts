/** 工作流、节点与运行只使用控制台接口。 */
import {
  jsonBody,
  jsonWrite,
  request,
  requestWithoutBody,
} from "../shared/http";

/** 工作流目录中的名称和维护权限。 */
export type WorkflowSummary = {
  workflow_id: string;
  name: string;
  deletable: boolean;
  editable: boolean;
};
/** 目录附带当前账号最近一次运行的状态。 */
export type WorkflowListItem = WorkflowSummary & {
  last_run_status?: RunStatus;
};
/** 精确工作节点版本引用。 */
export type NodeRef = { node_id: string; version: number };
/** 画布上的工作节点位置与参数。 */
export type FlowNode = {
  id: string;
  ref: NodeRef;
  x: number;
  y: number;
  parameters?: Record<string, string>;
  bindings?: Record<string, InputBinding>;
  name?: string;
};
/** 画布上的文本输入来源，按配方的输出键定位步骤。 */
export type InputBinding = {
  source: NodeStep["source"] | "upstream" | "annotation";
  node_id?: string;
  field?: string;
  text?: string;
};
/** 有向连线从输出端口到输入端口。 */
export type FlowEdge = { from: string; to: string };
/** 固定的输入和输出端点不占用节点列表。 */
export type Graph = { nodes: FlowNode[]; edges: FlowEdge[] };
/** 共享工作流当前保存的修订。 */
export type Workflow = WorkflowSummary & {
  revision: number;
  graph: Graph;
};
/** 节点库区分系统包装、可编辑定义和可运行版本。 */
export type WorkNodeSummary = NodeRef & {
  name: string;
  editable: boolean;
  system: boolean;
  ready: boolean;
  blocked_by?: string;
  step_count: number;
};
/** 单个算子步骤的输入映射和标注字段。 */
export type NodeStep = {
  operator_id: string;
  source: "episode" | "literal" | "parameter" | "previous";
  field?: string;
  text?: string;
  output: string;
};
/** 节点参数声明与步骤顺序。 */
export type NodeSpec = { parameters: string[]; steps: NodeStep[] };
/** 服务端按受支持的数据集适配器公开一种输入和命名输出。 */
export type FieldContract = {
  output: string;
  input_type: "text";
  output_type: "text";
  input_required: boolean;
  output_may_be_empty: boolean;
};
/** 节点详情包含所选草稿或版本的执行定义。 */
export type WorkNode = WorkNodeSummary & {
  revision?: number;
  spec: NodeSpec;
  fields: FieldContract[];
};
/** 运行检查点的四种持久化状态。 */
export type RunStatus = "PENDING" | "RUNNING" | "COMPLETED" | "FAILED";
/** 运行范围决定补算行为与结果是否共享。 */
export type RunMode = "all" | "node" | "through";
/** 历史记录只展示运行时固定的布局和 Episode 编号。 */
export type RunLayout = {
  nodes: { id: string; name: string; version: number; x: number; y: number }[];
  edges: FlowEdge[] | null;
  episodes: number[];
};
/** 运行只公开安全状态与经过适配的已提交结果。 */
export type Run = {
  run_id: string;
  mode: RunMode;
  target_node_id?: string;
  layout?: RunLayout;
  version: number;
  revision: number;
  input_dataset_id: string;
  result_dataset_id?: string;
  status: RunStatus;
  code?: string;
  started_at: string;
  ended_at?: string;
  steps?: RunStep[];
};
/** 单个 Episode 在某个工作节点内执行的算子步骤。 */
export type RunStep = {
  position: number;
  episode: number;
  node_name: string;
  node_id: string;
  operator_id: string;
  output?: { field: string; type: "text"; text: string };
  reused?: boolean;
  status: RunStatus;
  code?: string;
};
/** 创建运行时明确选择的输入与确认的工作流修订。 */
export type RunInput = {
  revision: number;
  dataset_id: string;
  mode: RunMode;
  target_node_id?: string;
};

const flows = "/internal/workflows";
const nodes = "/internal/work-nodes";

/** 按流程编号构造内部接口路径。 */
function flowPath(id: string) {
  return flows + "/" + encodeURIComponent(id);
}

/** 工作台共享的工作流目录。 */
export function listFlows(signal: AbortSignal) {
  return request<{ items: WorkflowListItem[] }>(flows, { signal });
}

/** 删除没有运行快照的工作流，等待服务端确认后再刷新目录。 */
export function deleteFlow(id: string) {
  return requestWithoutBody(flowPath(id), { method: "DELETE" });
}

/** 读取最后保存的定义，并收敛空数组的协议表示。 */
export async function getFlow(id: string, signal: AbortSignal) {
  const item = await request<Workflow>(flowPath(id), {
    signal,
  });
  return {
    ...item,
    graph: { nodes: item.graph.nodes ?? [], edges: item.graph.edges ?? [] },
  };
}

/** 从列表创建空白工作流，固定的输入与输出端点由画布呈现。 */
export function createFlow(name: string) {
  const graph: Graph = { nodes: [], edges: [] };
  return request<Workflow>(
    flows,
    jsonBody("POST", { name, revision: 0, graph }),
  );
}

/** 按修订保存工作流。 */
export function saveFlow(
  id: string,
  name: string,
  revision: number,
  graph: Graph,
) {
  return request<Workflow>(
    flowPath(id),
    jsonBody("PUT", { name, revision, graph }),
  );
}

/** 读取可访问的系统和成员工作节点。 */
export function listNodes(signal: AbortSignal) {
  return request<{ items: WorkNodeSummary[] }>(nodes, { signal });
}

/** 读取节点详情和声明参数。 */
export async function getNode(
  id: string,
  version: number,
  signal: AbortSignal,
) {
  const item = await request<WorkNode>(
    nodes + "/" + encodeURIComponent(id) + "?version=" + version,
    { signal },
  );
  return {
    ...item,
    spec: {
      parameters: item.spec.parameters ?? [],
      steps: item.spec.steps ?? [],
    },
  };
}

/** 新建或更新自定义工作节点草稿，可同时发布新版本。 */
export function saveNode(
  id: string,
  name: string,
  revision: number,
  spec: NodeSpec,
  publish: boolean,
) {
  const path = id ? nodes + "/" + encodeURIComponent(id) : nodes;
  return request<WorkNode>(
    path,
    jsonBody(id ? "PUT" : "POST", { name, revision, spec, publish }),
  );
}

/** 获取当前账号在这个工作流的运行历史。 */
export function listRuns(id: string, signal: AbortSignal) {
  return request<{ items: Run[] }>(flowPath(id) + "/runs", { signal });
}

/** 查看一个已提交的运行及各 Episode 步骤。 */
export function getRun(id: string, run: string, signal: AbortSignal) {
  return request<Run>(flowPath(id) + "/runs/" + encodeURIComponent(run), {
    signal,
  });
}

/** 重发同一次逻辑提交时，调用方应复用原键。 */
export function submitRun(id: string, input: RunInput, key: string) {
  return request<Run>(flowPath(id) + "/runs", jsonWrite("POST", key, input));
}
