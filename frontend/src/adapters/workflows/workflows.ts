/** 工作流、节点与运行只使用控制台接口。 */
import {
  jsonBody,
  jsonWrite,
  request,
  requestWithoutBody,
} from "../shared/http";

/** 所有成员共同维护的工作流摘要。 */
export type WorkflowSummary = {
  workflow_id: string;
  name: string;
  creator: string;
};
/** 目录缩略图仅含已保存的实例位置和连线，空图允许空数组或 null。 */
export type GraphPreview = {
  preview?: { x: number; y: number };
  nodes: Pick<FlowNode, "id" | "x" | "y">[] | null;
  edges: FlowEdge[] | null;
};
/** 目录将共享画布的缩略图与本人最近一次运行区分开。 */
export type WorkflowListItem = WorkflowSummary & {
  preview: GraphPreview;
  last_run_status?: RunStatus;
  last_run_at?: string;
};
/** 精确工作节点版本引用。 */
export type NodeRef = { node_id: string; version: number };
/** 数据节点没有算子版本或字段绑定。 */
export type DataKind = "input" | "append" | "join";
/** 画布实例的位置与配置。 */
export type FlowNode = {
  id: string;
  ref?: NodeRef;
  kind?: DataKind;
  primary?: string;
  x: number;
  y: number;
  steps?: StepBinding[];
  name?: string;
};
/** 工作节点公开的有序字段，路径为 JSON Pointer。 */
export type SchemaField = {
  path: string;
  label: string;
  type: string;
  item?: string;
  required?: boolean;
  semantic?: string;
  accepts?: string;
  source?: string;
  select?: string;
  default?: unknown;
  enum?: string[];
  min?: number;
  max?: number;
  per_episode?: boolean;
};
/** 同一算子可按场景选择不同的可绑定输入及下游结果。 */
export type WorkflowTemplate = {
  id: string;
  name: string;
  inputs: SchemaField[];
  outputs: SchemaField[];
};
/** 每个稳定步骤键只保存当前模板的字段选择。 */
export type StepBinding = {
  key: string;
  template?: string;
  bindings: InputBinding[];
};
/** 一项绑定只携带目标及所选来源的公开标识。 */
export type InputBinding = {
  target: string;
  source:
    | "episode"
    | "literal"
    | "upstream"
    | "annotation"
    | "default_model"
    | "camera";
  node_id?: string;
  output?: string;
  annotation_id?: string;
  path?: string;
  value?: unknown;
  camera?: string;
  first_available?: boolean;
};
/** 有向连线从输出端口到输入端口。 */
export type FlowEdge = { from: string; to: string };
/** 固定的输入和输出端点不占用节点列表。 */
export type Graph = {
  primary?: string;
  preview?: { x: number; y: number };
  nodes: FlowNode[];
  edges: FlowEdge[];
};
/** 共享工作流当前保存的修订。 */
export type Workflow = WorkflowSummary & {
  revision: number;
  graph: Graph;
};
/** 画布按算子契约版本选择工作节点。 */
export type WorkNodeSummary = NodeRef & {
  name: string;
  ready: boolean;
  blocked_by?: string;
  step_count: number;
};
/** 单个算子步骤的输入映射和标注字段。 */
export type NodeStep = {
  key: string;
  operator_id: string;
  output: string;
};
/** 工作节点对应一个算子步骤。 */
export type NodeSpec = { steps: [NodeStep] };
/** 服务端按算子契约提供逐条映射与结果字段。 */
export type FieldContract = {
  templates: WorkflowTemplate[];
  operator_name: string;
  output: string;
  action_segments?: boolean;
};
/** 节点详情包含所选代码版本的执行定义。 */
export type WorkNode = WorkNodeSummary & {
  spec: NodeSpec;
  fields: FieldContract[];
};
/** 运行检查点的四种持久化状态。 */
export type RunStatus = "PENDING" | "RUNNING" | "COMPLETED" | "FAILED";
/** 运行范围决定补算行为与结果是否共享。 */
export type RunMode = "all" | "node" | "through";
/** 历史记录只展示运行时固定的布局和 Episode 编号。 */
export type RunLayout = {
  counts?: Record<string, number>;
  nodes: {
    id: string;
    kind?: DataKind;
    name: string;
    version: number;
    x: number;
    y: number;
  }[];
  edges: FlowEdge[] | null;
  episodes: number[];
};
/** 运行只公开安全状态与经过适配的已提交结果。 */
export type Run = {
  hidden_from_history?: boolean;
  inputs?: Record<string, string>;
  run_id: string;
  mode: RunMode;
  target_node_id?: string;
  layout?: RunLayout;
  version: number;
  revision: number;
  input_dataset_id: string;
  result_dataset_id?: string;
  result_dataset_deleted?: boolean;
  status: RunStatus;
  code?: string;
  started_at: string;
  ended_at?: string;
  steps?: RunStep[];
};
/** 单个 Episode 在某个工作节点内执行的算子步骤。 */
export type RunStep = {
  message?: string;
  window_start?: number;
  window_end?: number;
  partial?: boolean;
  position: number;
  episode: number;
  node_name: string;
  node_id: string;
  operator_id: string;
  output?: { field: string; type: string; text: string };
  reused?: boolean;
  status: RunStatus;
  code?: string;
};
/** 创建运行时明确选择的输入与确认的工作流修订。 */
export type RunInput = {
  inputs?: Record<string, string>;
  basis?: string;
  parallelism?: number;
  resume_run_id?: string;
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

/** 删除当前工作流定义，等待服务端确认后再刷新目录。 */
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
    graph: {
      ...item.graph,
      nodes: item.graph.nodes ?? [],
      edges: item.graph.edges ?? [],
    },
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

/** 读取当前工作台可选的工作节点。 */
export function listNodes(signal: AbortSignal) {
  return request<{ items: WorkNodeSummary[] }>(nodes, { signal });
}

/** 读取节点详情和声明参数。 */
export function getNode(id: string, version: number, signal: AbortSignal) {
  return request<WorkNode>(
    nodes + "/" + encodeURIComponent(id) + "?version=" + version,
    { signal },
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

/** 目录和任务中心使用同一弹窗地址，未选择记录时仅打开本人运行列表。 */
export function workflowHistoryPath(workflowID: string, runID?: string) {
  const params = new URLSearchParams({ history: workflowID });
  if (runID) {
    params.set("run", runID);
  }
  return "/workflows?" + params;
}

/** 只解析平台签发的流程与回执编号，避免将任意地址片段交给业务请求。 */
export function workflowHistorySelection(params: Pick<URLSearchParams, "get">) {
  const workflow = params.get("history") ?? "";
  const run = params.get("run") ?? "";
  const historyID = /^flow_[0-9a-f]{32}$/.test(workflow) ? workflow : "";
  const runID = historyID && /^run_[0-9a-f]{32}$/.test(run) ? run : "";
  return { historyID, runID };
}

/** 只读预检的阻塞原因与运行时检查项，无法估算时省略计数。 */
export type Preflight = {
  counts?: Record<string, number>;
  runnable: boolean;
  basis?: string;
  episodes?: number;
  expanded_steps?: number;
  reused_steps?: number;
  max_submissions?: number;
  issues: {
    severity: "blocking" | "runtime";
    code: string;
    node_id?: string;
    target?: string;
    message: string;
    affected_count?: number;
  }[];
};

/** 仅编译已保存修订，不创建任务或幂等回执。 */
export function preflight(id: string, input: RunInput, signal?: AbortSignal) {
  return request<Preflight>(flowPath(id) + "/preflight", {
    ...jsonBody("POST", input),
    signal,
  });
}
