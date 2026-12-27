/** 以固定布局显示测试状态、脱敏诊断和按时间排列的执行事件。 */
import Link from "next/link";
import type {
  OperatorRun,
  OperatorTestEvent,
} from "../../adapters/admin/operator-runs";
import type { ApiProblem } from "../../adapters/shared/http";
import { Feedback } from "../../components/feedback";

const statusLabels = {
  QUEUED: "等待执行",
  RUNNING: "正在执行",
  SUCCEEDED: "测试通过",
  FAILED: "测试失败",
};

const eventLabels: Readonly<Record<string, string>> = {
  accepted: "测试已受理",
  claimed: "开始执行",
  reclaimed: "恢复中断的执行",
  checking_access: "检查运行权限",
  reading_input: "读取固定输入数据集",
  executing: "运行算子",
  clip_preparing: "准备视频片段",
  model_dispatch: "已记录模型派发，开始请求",
  model_response: "收到模型响应",
  annotation_validated: "标注结果校验通过",
  saving_output: "保存并校验测试产物",
  verifying_output: "回读并核验结果",
  completing_test: "复核依赖并提交测试结果",
  succeeded: "测试通过",
  failed: "测试失败",
};

/** 测试回执展示所需的状态和操作，与提交表单分开。 */
export interface TestReceiptState {
  runID?: string;
  result?: OperatorRun;
  pollError?: ApiProblem;
  /** 继续查询当前回执。 */
  retry(): void;
  /** 清除当前回执并打开新测试表单。 */
  clear(): void;
}

/** 显示控制台提供的安全错误信息，便于按错误码和请求编号排查。 */
export function TestProblem({
  title,
  problem,
}: {
  title: string;
  problem: ApiProblem;
}) {
  return (
    <span className="model-test-problem">
      <strong>{title}</strong>
      {problem.message && <span>{problem.message}</span>}
      {problem.code && (
        <span>
          错误码：<code>{problem.code}</code>
        </span>
      )}
      {problem.request_id && (
        <span>
          请求编号：<code>{problem.request_id}</code>
        </span>
      )}
    </span>
  );
}

/** 一条日志可附带 Episode 原始索引和 HTTP 状态；本地阶段没有这两项。 */
function TestEventLine({ event }: { event: OperatorTestEvent }) {
  return (
    <li>
      <time dateTime={event.at}>
        {new Date(event.at).toLocaleTimeString("zh-CN", { hour12: false })}
      </time>
      <span>
        {eventLabels[event.code] ?? "执行事件"}
        {event.episode_index !== undefined &&
          " · Episode " + event.episode_index}
        {event.http_status !== undefined && " · HTTP " + event.http_status}
      </span>
    </li>
  );
}

/** 读取失败时保留已显示回执；重试按钮只读取同一个运行。 */
export function OperatorRunReceipt({ run }: { run: TestReceiptState }) {
  const result = run.result;
  const events = result?.events ?? [];
  const failed = result?.status === "FAILED";
  const succeeded = result?.status === "SUCCEEDED";
  const lastPhase = events.at(
    failed && events.at(-1)?.code === "failed" ? -2 : -1,
  );
  return (
    <div className="model-test-receipt">
      <div className="model-test-summary">
        <div className="model-test-result" role="status">
          <strong>
            {result ? statusLabels[result.status] : "正在读取测试回执"}
          </strong>
          <span>
            运行编号：<code>{run.runID}</code>
          </span>
          {failed && lastPhase && (
            <span>失败位置：{eventLabels[lastPhase.code] ?? "执行过程"}</span>
          )}
          {succeeded && result.output && (
            <>
              <span>
                隔离结果：<code>{result.output.dataset_id}</code>
              </span>
              <span>
                快照：<code>{result.output.snapshot_id}</code>
              </span>
              <span>{result.output.episode_count} 条 Episode</span>
            </>
          )}
        </div>
        {run.pollError && (
          <Feedback
            kind="error"
            action={
              <button type="button" onClick={run.retry}>
                重新读取
              </button>
            }
          >
            <TestProblem title="无法读取最新状态" problem={run.pollError} />
          </Feedback>
        )}
        {failed && (
          <Feedback
            kind="error"
            action={
              (result.error?.field === "download_domain" ||
                result.error?.field === "s3_endpoint") && (
                <Link href="/admin/storage">打开存储管理</Link>
              )
            }
          >
            <TestProblem
              title="执行失败"
              problem={result.error ?? { message: "算子测试未完成。" }}
            />
          </Feedback>
        )}
      </div>
      <section
        className="model-test-log"
        aria-labelledby="model-test-log-heading"
      >
        <h3 id="model-test-log-heading">执行日志</h3>
        {events.length > 0 ? (
          <div
            className="model-test-log-scroll"
            role="region"
            aria-label="日志列表"
            tabIndex={0}
          >
            <ol>
              {events.map((event) => (
                <TestEventLine key={event.sequence} event={event} />
              ))}
            </ol>
          </div>
        ) : (
          <p className="muted">
            {result ? "此运行没有阶段日志。" : "等待测试回执。"}
          </p>
        )}
      </section>
      {(failed || succeeded || (run.pollError && !result)) && (
        <div className="modal-actions">
          <button type="button" onClick={run.clear}>
            {result ? "新建测试" : "返回测试表单"}
          </button>
        </div>
      )}
    </div>
  );
}
