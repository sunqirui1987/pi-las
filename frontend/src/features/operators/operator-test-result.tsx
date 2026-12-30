/** 展示在线测试进度、可复制结果和原任务的恢复操作。 */
import { FlaskConical } from "lucide-react";
import type { ResultView } from "../../adapters/operators/catalog";
import type { OperatorReceipt } from "../../adapters/operators/runs";
import { EmptyState, Feedback } from "../../components/feedback";
import { OperatorReport } from "./operator-report";
import { OperatorCode } from "./operator-code";
import { formatJSON, formatJSONText, jsonObject } from "./operator-json";

/** 将已保存的任务状态转为页面状态。 */
const taskLabels = {
  PENDING: "等待执行",
  RUNNING: "正在执行",
  COMPLETED: "运行成功",
  FAILED: "运行失败",
  TIMEOUT: "执行超时",
};

/** 回执面板只接收任务状态与可用操作，不发起请求。 */
type ResultProps = {
  exampleOutput?: unknown;
  resultView?: ResultView;
  task?: string;
  receipt?: OperatorReceipt;
  responseJSON?: string;
  annotationField?: string;
  error: string;
  busy: boolean;
  /** 查询原任务号。 */
  onRetry?: () => void;
  /** 离开当前回执，开始编辑新任务。 */
  next?: {
    label: string;
    /** 按界面提示打开编辑区。 */
    onClick: () => void;
  };
};

/** 标注结果内嵌 JSON 文本，能展开时单独展示，同时保留原始输出。 */
function readAnnotation(output: unknown, field?: string) {
  if (!field) {
    return undefined;
  }
  const summary = jsonObject(output)?.[field];
  if (typeof summary !== "string") {
    return undefined;
  }
  try {
    return jsonObject(JSON.parse(summary));
  } catch {
    return undefined;
  }
}

/** 用回执时间展示从受理到结算的总耗时，包含排队。 */
function receiptDuration(receipt?: OperatorReceipt) {
  const end = receipt?.metadata.end_time;
  const start = receipt?.metadata.submit_time;
  if (!start || !end) {
    return undefined;
  }
  const milliseconds = Date.parse(end) - Date.parse(start);
  if (!Number.isFinite(milliseconds) || milliseconds < 0) {
    return undefined;
  }
  return new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 }).format(
    milliseconds / 1000,
  );
}

/** 结果区依次展示空态、执行进度和已结算的输出。 */
export function OperatorTestResult({
  exampleOutput,
  resultView,
  task,
  receipt,
  responseJSON,
  annotationField,
  error,
  busy,
  onRetry,
  next,
}: ResultProps) {
  const status = receipt?.metadata.task_status;
  const unknown = receipt?.metadata.business_code === "MODEL_RESULT_UNKNOWN";
  const duration = receiptDuration(receipt);
  const annotation = readAnnotation(receipt?.data, annotationField);
  const output = formatJSON(receipt?.data) ?? "";
  return (
    <section
      className="operator-test-panel operator-test-result"
      aria-label="测试结果"
    >
      <h3>测试结果</h3>
      {task ? (
        <>
          <p className="operator-test-status" role="status">
            <strong>
              {unknown
                ? "结果未确认"
                : status
                  ? taskLabels[status]
                  : "正在查询"}
            </strong>
          </p>
          <p className="operator-task-id">
            任务 ID <code>{task}</code>
            {duration !== undefined && <> · 受理至结束 {duration} 秒</>}
          </p>
          {error && <Feedback kind="error">{error}</Feedback>}
          {receipt?.metadata.error_msg && (
            <Feedback kind="error">
              {receipt.metadata.error_msg}（{receipt.metadata.business_code}）
            </Feedback>
          )}
          {unknown && (
            <p>
              平台未自动重发。请先核对上游服务的调用记录，再决定是否发起新任务。
            </p>
          )}
          {status === "COMPLETED" && (
            <OperatorReport view={resultView} data={receipt?.data} />
          )}
          {status === "COMPLETED" &&
            (annotation ? (
              <OperatorCode
                label="复制标注结果"
                language="标注结果 · JSON"
                code={formatJSON(annotation)}
              />
            ) : (
              <OperatorCode
                label="复制任务结果"
                language="输出 JSON"
                code={output}
              />
            ))}
          {responseJSON && (
            <details className="operator-doc-disclosure">
              <summary>完整任务回执 JSON</summary>
              <OperatorCode
                label="复制完整任务回执"
                language="平台回执 · JSON"
                code={formatJSONText(responseJSON)}
                copyText={responseJSON}
              />
            </details>
          )}
          {(onRetry || next) && (
            <div className="operator-test-controls">
              {onRetry && (
                <button type="button" onClick={onRetry}>
                  重试查询
                </button>
              )}
              {next && (
                <button type="button" onClick={next.onClick}>
                  {next.label}
                </button>
              )}
            </div>
          )}
        </>
      ) : busy ? (
        <Feedback kind="loading">正在提交测试。</Feedback>
      ) : (
        <>
          <EmptyState
            icon={FlaskConical}
            title="还没有测试结果"
            description="运行测试后在这里查看进度和输出。"
          />
          {exampleOutput !== undefined && (
            <details className="operator-doc-disclosure">
              <summary>查看示例输出</summary>
              <OperatorCode
                label="复制示例输出"
                language="示例 · JSON"
                code={formatJSON(exampleOutput)}
              />
            </details>
          )}
        </>
      )}
    </section>
  );
}
