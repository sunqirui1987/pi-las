/** 数据集算子测试适配器提交完整数据集，并只读取当前管理员的 TEST 回执。 */
import type { DatasetFormat } from "../datasets/datasets";
import { operatorVersionPath } from "../operators/catalog";
import { jsonWrite, request, type ApiProblem } from "../shared/http";

/** 数据集算子测试提交一个可读数据集和一个已授权的待写入目标。 */
export interface OperatorRunInput {
  dataset_id: string;
  result_connection_id: string;
  confirm_external: boolean;
  parameters: Record<string, unknown>;
}

/** TEST 回执只描述本次运行状态，不承诺结果超出接口返回范围的持久性。 */
export interface OperatorRun {
  run_id: string;
  operator_id: string;
  operator_version: string;
  status: "QUEUED" | "RUNNING" | "SUCCEEDED" | "FAILED";
  output?: {
    dataset_id: string;
    snapshot_id: string;
    format: DatasetFormat;
    episode_count: number;
  };
  error?: ApiProblem;
  events?: OperatorTestEvent[];
  steps: { node_id: string; status: string }[];
}

/** 服务端按测试运行保存的诊断阶段；不含视频、提示词或地址。 */
export interface OperatorTestEvent {
  sequence: number;
  code: string;
  at: string;
  episode_index?: number;
  http_status?: number;
}

/** 从详情链接恢复数据集算子测试回执，只接受平台运行编号。 */
export function operatorRunFromQuery(run: string | string[] | undefined) {
  if (typeof run === "string" && /^run_[a-f0-9]{32}$/.test(run)) {
    return run;
  }
  return undefined;
}

/** 生成代码版本的数据集算子测试入口。 */
function endpoint(id: string, version: string) {
  return "/internal/admin" + operatorVersionPath(id, version) + "/runs";
}

/** 提交完整数据集测试；调用方在未确认受理时复用幂等键。 */
export function submitOperatorRun(
  id: string,
  version: string,
  input: OperatorRunInput,
  key: string,
) {
  return request<OperatorRun>(
    endpoint(id, version),
    jsonWrite("POST", key, input),
  );
}

/** 读取当前管理员已受理的 TEST 回执，不重放算子调用。 */
export function getOperatorRun(
  id: string,
  version: string,
  runID: string,
  signal: AbortSignal,
) {
  return request<OperatorRun>(
    endpoint(id, version) + "/" + encodeURIComponent(runID),
    {
      signal,
    },
  );
}
