/** 读取任务摘要，并按原业务入口读取当前账号的详细回执。 */
import { pollOperatorTask, type OperatorReceipt } from "../operators/runs";
import { request } from "../shared/http";
import { getRun, workflowHistoryPath, type Run } from "../workflows/workflows";

/** 工作流与独立算子运行的列表字段。 */
export type TaskSummary = {
  id: string;
  kind: "console" | "workflow";
  resource_id: string;
  name?: string;
  status: OperatorReceipt["metadata"]["task_status"];
  submitted_at: string;
};

/** 按发起时间从新到旧返回一页本人任务。 */
type TaskPage = { items: TaskSummary[]; next_cursor?: string };

/** 将现有回执映射为面板共用字段，保留原始算子输出和工作流步骤。 */
export type TaskDetail = {
  status: TaskSummary["status"];
  submittedAt: string;
  endedAt?: string;
  code?: string;
  message?: string;
  responseJSON?: string;
  workflow?: Run;
};

/** 仅向同源控制台请求当前页；游标由服务端提供。 */
export function listTasks(cursor: string, signal: AbortSignal) {
  const query = cursor ? "?" + new URLSearchParams({ cursor }) : "";
  return request<TaskPage>("/internal/tasks" + query, { signal });
}

/** 使用各自的权限入口查询已保存回执，不重新提交任务。 */
export async function getTaskDetail(
  task: TaskSummary,
  signal: AbortSignal,
): Promise<TaskDetail> {
  if (task.kind === "workflow") {
    const workflow = await getRun(task.resource_id, task.id, signal);
    return {
      status: workflow.status,
      submittedAt: workflow.started_at,
      endedAt: workflow.ended_at,
      code: workflow.code,
      workflow,
    };
  }
  const { receipt, responseJSON } = await pollOperatorTask(
    { operator_id: task.resource_id },
    task.id,
    signal,
  );
  const metadata = receipt.metadata;
  return {
    status: metadata.task_status,
    submittedAt: metadata.submit_time,
    endedAt: metadata.end_time,
    code: metadata.error_msg ? metadata.business_code : undefined,
    message: metadata.error_msg,
    responseJSON:
      metadata.task_status === "COMPLETED" ? responseJSON : undefined,
  };
}

/** 返回本人工作流运行或控制台算子回执的详情地址。 */
export function taskReceiptHref(task: TaskSummary) {
  const id = encodeURIComponent(task.resource_id);
  if (task.kind === "workflow") {
    return workflowHistoryPath(task.resource_id, task.id);
  }
  return "/operators/" + id + "?" + new URLSearchParams({ task: task.id });
}
