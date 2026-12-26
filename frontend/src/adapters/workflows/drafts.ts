/** 工作流适配器负责控制台草稿和已保存版本的请求。 */
import { jsonWrite, request, requestWithoutBody } from "../shared/http";

/** 工作流节点固定算子版本；坐标不属于业务图。 */
export interface GraphNode {
  id: string;
  operator_id: string;
  version: string;
  parameters?: Record<string, unknown>;
  field_mapping?: Record<string, string>;
  retry?: { max_retries: number; interval_seconds: number };
}

/** 工作流边的两端均使用节点标识加端口名。 */
export interface GraphEdge {
  from: string;
  to: string;
}

/** 工作流业务定义，可单独保存成不可变版本。 */
export interface Graph {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

/** 服务端已确认的草稿状态。 */
export interface Draft {
  workflow_id: string;
  name: string;
  revision: number;
  latest_version: number;
  graph: Graph;
}

/** 按标识和递增编号访问的已发布版本。 */
export interface WorkflowVersion {
  workflow_id: string;
  version: number;
  graph: Graph;
}

/** 构造当前账号的工作流请求地址。 */
function base() {
  return "/internal" + "/workflows";
}

/** 读取当前账号的工作流列表。 */
export async function listDrafts(signal: AbortSignal) {
  const result = await request<{ items: Draft[] }>(base(), { signal });
  return result.items;
}

/** 使用名称创建空白草稿，重试沿用调用方提供的幂等键。 */
export function createDraft(name: string, key: string) {
  return request<Draft>(base(), jsonWrite("POST", key, { name }));
}

/** 读取可编辑图及当前服务端修订。 */
export function readDraft(id: string, signal?: AbortSignal) {
  return request<Draft>(base() + "/" + encodeURIComponent(id), {
    signal,
  });
}

/** 更新名称，服务端不会修改草稿图或版本。 */
export function renameWorkflow(id: string, name: string, key: string) {
  return request<{ name: string }>(
    base() + "/" + encodeURIComponent(id),
    jsonWrite("PATCH", key, { name }),
  );
}

/** 删除指定工作流入口，重试沿用调用方保存的幂等键。 */
export function deleteWorkflow(id: string, key: string) {
  return requestWithoutBody(base() + "/" + encodeURIComponent(id), {
    method: "DELETE",
    headers: { "Idempotency-Key": key },
  });
}

/** 旧修订不会覆盖服务端已提交的编辑。 */
export function saveDraft(
  id: string,
  revision: number,
  graph: Graph,
  key: string,
) {
  return request<Draft>(
    base() + "/" + encodeURIComponent(id) + "/draft",
    jsonWrite("PUT", key, { revision, graph }),
  );
}

/** 将指定草稿修订固化为新版本；不会触发运行。 */
export function publishDraft(id: string, revision: number, key: string) {
  return request<WorkflowVersion>(
    base() + "/" + encodeURIComponent(id) + "/versions",
    jsonWrite("POST", key, { revision }),
  );
}

/** 读取运行绑定的不可变图，用于判断结果是否可显示在当前草稿节点。 */
export function readVersion(id: string, version: number, signal: AbortSignal) {
  return request<WorkflowVersion>(
    base() + "/" + encodeURIComponent(id) + "/versions/" + version,
    { signal },
  );
}
