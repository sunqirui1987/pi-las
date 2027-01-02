/** 工作流级别的错误按固定分类展示。步骤可携带任务结算时生成的脱敏说明。 */
const reasons = new Map([
  [
    "PROJECTION_INVALID",
    "算子已完成，结果未写入。请检查类型、时间范围和 64 KiB 上限。新运行可能再次收费。",
  ],
  [
    "MODEL_RESULT_UNKNOWN",
    "未能确认模型结果。为避免重复调用，系统没有自动重发。",
  ],
  ["NO_ALLOWED_ROUTE", "执行权限、模型连接或输入数据不可用，请检查运行配置。"],
  ["INPUT_REVISION_CHANGED", "输入已变化，请重新检查数据集和节点配置。"],
  ["TIMEOUT", "本次运行已超时。"],
  ["FORBIDDEN", "执行权限或依赖校验未通过。"],
  ["INVALID_INPUT", "输入与算子要求不符，请检查本条数据和字段绑定。"],
  ["OPERATOR_OUTPUT_INVALID", "算子输出不符合结果格式或大小限制。"],
  [
    "OPERATOR_FAILED",
    "算子调用失败，请核对输入和服务配置。视频模型请检查模型 ID 和视频输入权限。",
  ],
  [
    "STORAGE_UNAVAILABLE",
    "暂时无法读取存储。请检查录制来源和网络，恢复后可尝试继续运行。",
  ],
  ["CONFLICT", "运行依赖已变化，请检查节点和连接配置。"],
  ["WORKFLOW_FAILED", "工作流执行失败，请查看运行记录。"],
]);

/** 概览与表格显示简短提示，详情还显示原始错误码。 */
export function workflowFailure(
  code: string,
  detail = false,
  step?: { code?: string; message?: string },
) {
  const message = (step?.code === code && step.message) || reasons.get(code);
  if (!message) return code;
  return detail ? message + "（" + code + "）" : message;
}
