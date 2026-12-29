/** 使用统一 Submit / Poll 请求独立算子；data 由算子定义。 */
import { jsonBody, jsonWrite, request, send } from "../shared/http";

/** Submit 与 Poll 都使用算子 ID。 */
export interface OperatorRef {
  operator_id: string;
}

/** 任务完成后，data 可以是任意 JSON 值。 */
export interface OperatorReceipt {
  metadata: {
    task_id: string;
    task_status: "PENDING" | "RUNNING" | "COMPLETED" | "FAILED" | "TIMEOUT";
    business_code: string;
    error_msg: string;
    submit_time: string;
    end_time?: string;
  };
  data?: unknown;
}

/** 同时保留已解析状态与平台回执原文，复制时不重编码业务数字。 */
interface OperatorPollResult {
  receipt: OperatorReceipt;
  responseJSON: string;
}

/** 从详情链接恢复平台任务编号。 */
export function operatorRunFromQuery(task: string | string[] | undefined) {
  return typeof task === "string" && /^task_[a-f0-9]{32}$/.test(task)
    ? task
    : undefined;
}

/** 使用已验证的 JSON 文本，保留用户输入的数字精度。 */
export function submitOperatorTask(
  payload: string,
  confirmExternal: boolean,
  key: string,
) {
  const body = confirmExternal
    ? payload.trimEnd().slice(0, -1) + ',"confirm_external":true}'
    : payload;
  return request<OperatorReceipt>("/internal/operators/submit", {
    ...jsonWrite("POST", key, null),
    body,
  });
}

/** Poll 只读原回执，临时查询失败不重新提交。 */
export async function pollOperatorTask(
  ref: OperatorRef,
  task: string,
  signal: AbortSignal,
): Promise<OperatorPollResult> {
  const response = await send("/internal/operators/poll", {
    ...jsonBody("POST", { ...ref, task_id: task }),
    signal,
  });
  const responseJSON = await response.text();
  return { receipt: JSON.parse(responseJSON) as OperatorReceipt, responseJSON };
}
