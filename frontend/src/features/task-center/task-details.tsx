/** 在任务中心查看已保存的回执及原页面入口。 */
import { workflowFailure } from "../../adapters/workflows/failure";
import { ExternalLink } from "lucide-react";
import type { Run } from "../../adapters/workflows/workflows";
import {
  taskReceiptHref,
  type TaskSummary,
} from "../../adapters/task-center/tasks";
import { Feedback } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import { formatJSONText } from "../operators/operator-json";
import { taskKindText, TaskStatus, TaskTime } from "./task-fields";
import { useTaskDetail } from "./use-task-center";

/** 随状态变化更新细节；只有原回执成功才展示其内容。 */
export function TaskDetails({ task }: { task: TaskSummary }) {
  const detail = useTaskDetail(task);
  const receipt = detail.error ? undefined : detail.value;
  const status = receipt?.status ?? (detail.error ? undefined : task.status);
  return (
    <section className="task-center-details" aria-label="任务详情">
      <header>
        <div>
          <small className="muted">{taskKindText[task.kind]}</small>
          <h3>{task.name || task.resource_id}</h3>
        </div>
        {status && <TaskStatus status={status} />}
      </header>
      <dl>
        <dt>任务编号</dt>
        <dd>
          <code>{task.id}</code>
        </dd>
        <dt>发起时间</dt>
        <dd>
          <TaskTime value={receipt?.submittedAt ?? task.submitted_at} />
        </dd>
        {receipt?.endedAt && (
          <>
            <dt>结束时间</dt>
            <dd>
              <TaskTime value={receipt.endedAt} />
            </dd>
          </>
        )}
      </dl>
      <ResourceFeedback {...detail} />
      {receipt?.code && (
        <Feedback kind="error">
          {receipt.message
            ? receipt.message + "（" + receipt.code + "）"
            : workflowFailure(receipt.code, true)}
        </Feedback>
      )}
      {receipt?.workflow && <WorkflowChecks run={receipt.workflow} />}
      {receipt?.responseJSON && (
        <details className="task-center-output">
          <summary>查看输出和完整回执</summary>
          <pre tabIndex={0} aria-label="任务回执 JSON">
            {formatJSONText(receipt.responseJSON)}
          </pre>
        </details>
      )}
      <a
        href={taskReceiptHref(task)}
        target="_blank"
        rel="noopener"
        className="task-center-link"
      >
        <ExternalLink size={15} aria-hidden /> 在新标签页打开原回执
      </a>
    </section>
  );
}

/** 只展开该次运行的工作节点检查点，并提供已提交的结果入口。 */
function WorkflowChecks({ run }: { run: Run }) {
  const steps = run.steps ?? [];
  const done = steps.filter((step) => step.status === "COMPLETED").length;
  return (
    <>
      <div className="task-center-workflow-links">
        <span>工作流版本 v{run.version}</span>
        {run.result_dataset_id && (
          <a
            href={"/datasets/" + encodeURIComponent(run.result_dataset_id)}
            target="_blank"
            rel="noopener"
          >
            查看结果数据集
          </a>
        )}
        {run.result_dataset_deleted && <span>结果数据集已删除</span>}
      </div>
      {steps.length > 0 && (
        <section className="task-center-checks" aria-label="工作流步骤">
          <h4>
            工作流步骤{" "}
            <small>
              {done} / {steps.length} 完成
            </small>
          </h4>
          <ol>
            {steps.map((step) => (
              <li key={step.position}>
                <div>
                  <strong>{step.node_name}</strong>
                  <small>
                    Episode {step.episode} · {step.operator_id}
                  </small>
                  {step.code && (
                    <small className="danger" title={step.code}>
                      {workflowFailure(step.code)}
                    </small>
                  )}
                </div>
                <TaskStatus status={step.status} />
              </li>
            ))}
          </ol>
        </section>
      )}
    </>
  );
}
