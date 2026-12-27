/** 控制台正式工作流运行协议；每次运行固定一个输入和一个输出数据集。 */
import { jsonWrite, request } from "../shared/http";

/** 提交已保存版本的整批运行。 */
export type RunInput = {
  workflow_version: number;
  dataset_id: string;
  result_connection_id: string;
  confirm_external: boolean;
};

/** 运行只公开可用于控制台展示的错误信息。 */
export type RunError = {
  code?: string;
  message: string;
  node_id?: string;
};

/** 正式运行及其固定输出。 */
export type WorkflowRun = {
  run_id: string;
  workflow_version?: number;
  operator_id?: string;
  operator_version?: string;
  status: "QUEUED" | "RUNNING" | "SUCCEEDED" | "FAILED";
  snapshot_id?: string;
  output?: {
    dataset_id: string;
    snapshot_id: string;
    format: string;
    episode_count: number;
  };
  steps: { node_id: string; status: string }[];
  error?: RunError;
};

/** 生成当前工作流的控制台运行路径。 */
function endpoint(workflow: string) {
  return "/internal/workflows/" + encodeURIComponent(workflow) + "/runs";
}

/** 读取当前工作流最近创建的正式运行。 */
export function listRuns(workflow: string, signal: AbortSignal) {
  return request<{ items: WorkflowRun[] }>(endpoint(workflow), { signal });
}

/** 提交失败重试时由调用者复用同一个幂等键。 */
export function startRun(workflow: string, input: RunInput, key: string) {
  return request<WorkflowRun>(
    endpoint(workflow),
    jsonWrite("POST", key, input),
  );
}

/** 查询已受理的正式运行，不产生新的执行。 */
export function readRun(workflow: string, runID: string, signal: AbortSignal) {
  return request<WorkflowRun>(
    endpoint(workflow) + "/" + encodeURIComponent(runID),
    { signal },
  );
}
