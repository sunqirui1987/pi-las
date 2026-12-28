/** 展示在线测试进度、可复制结果和原任务的恢复操作。 */
import { FlaskConical } from "lucide-react";
import type { OperatorReceipt } from "../../adapters/operators/runs";
import { EmptyState, Feedback } from "../../components/feedback";
import { OperatorCode } from "./operator-code";
import { formatJSON, jsonObject } from "./operator-json";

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
  task?: string;
  receipt?: OperatorReceipt;
  annotationField?: string;
  error: string;
  busy: boolean;
  /** 查询原任务号。 */
  onRetry?: () => void;
  /** 离开当前回执，开始编辑新任务。 */
  next?: { label: string; onClick: () => void };
};

/** 标注结果内嵌 JSON 文本，能展开时单独展示，同时保留原始输出。 */
function readAnnotation(output: unknown, field?: string) {
  if (!field) return undefined;
  const summary = jsonObject(output)?.[field];
  if (typeof summary !== "string") return undefined;
  try {
    return jsonObject(JSON.parse(summary));
  } catch {
    return undefined;
  }
}

/** 结果区依次展示空态、执行进度和已结算的输出。 */
export function OperatorTestResult({
  task,
  receipt,
  annotationField,
  error,
  busy,
  onRetry,
  next,
}: ResultProps) {
  const status = receipt?.metadata.task_status;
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
            <strong>{status ? taskLabels[status] : "正在查询"}</strong>
          </p>
          <p className="operator-task-id">
            任务 ID <code>{task}</code>
          </p>
          {error && <Feedback kind="error">{error}</Feedback>}
          {receipt?.metadata.error_msg && (
            <Feedback kind="error">
              {receipt.metadata.error_msg}（{receipt.metadata.business_code}）
            </Feedback>
          )}
          {receipt?.metadata.business_code === "MODEL_RESULT_UNKNOWN" && (
            <p>请先按任务 ID 核对结果，避免重复调用模型。</p>
          )}
          {status === "COMPLETED" &&
            (annotation ? (
              <>
                <OperatorCode
                  label="复制标注结果"
                  language="标注结果 · JSON"
                  code={formatJSON(annotation)}
                />
                <details className="operator-doc-disclosure">
                  <summary>原始输出 JSON</summary>
                  <OperatorCode
                    label="复制任务结果"
                    language="输出 JSON"
                    code={output}
                  />
                </details>
              </>
            ) : (
              <OperatorCode
                label="复制任务结果"
                language="输出 JSON"
                code={output}
              />
            ))}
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
        <EmptyState
          icon={FlaskConical}
          title="还没有测试结果"
          description="运行测试后在这里查看进度和输出。"
        />
      )}
    </section>
  );
}
