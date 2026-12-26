/** 正式运行的提交面板和历史详情共用状态与输出展示。 */
import type { WorkflowRun } from "../../adapters/workflows/runs";
import { Feedback } from "../../components/feedback";

/** 将执行状态转换为控制台文案。 */
export const runStatusLabels: Readonly<Record<string, string>> = {
  QUEUED: "排队中",
  RUNNING: "运行中",
  SUCCEEDED: "已完成",
  FAILED: "失败",
  SKIPPED: "未执行",
};

/** 展示固定版本、步骤和最终结果数据集。 */
export function RunResult({ run }: { run: WorkflowRun }) {
  return (
    <section className="workflow-run-result" aria-label="运行结果">
      <p role="status">
        {run.workflow_version ? "v" + run.workflow_version + " · " : ""}
        {runStatusLabels[run.status] ?? run.status}
      </p>
      <p className="muted">运行 ID：{run.run_id}</p>
      {run.snapshot_id && <p>输入快照：{run.snapshot_id}</p>}
      {run.error && (
        <Feedback kind="error">
          {run.error.message}
          {run.error.code ? "（" + run.error.code + "）" : ""}
        </Feedback>
      )}
      {run.output && (
        <div className="workflow-run-output">
          <strong>输出数据集</strong>
          <p>{run.output.dataset_id}</p>
          <p>快照：{run.output.snapshot_id}</p>
          <p>格式：{run.output.format}</p>
          <p>Episode：{run.output.episode_count}</p>
        </div>
      )}
      <details>
        <summary>节点状态</summary>
        {run.steps.length ? (
          <ul>
            {run.steps.map((step) => (
              <li key={step.node_id}>
                {step.node_id} · {runStatusLabels[step.status] ?? step.status}
              </li>
            ))}
          </ul>
        ) : (
          <p className="muted">尚无节点状态。</p>
        )}
      </details>
    </section>
  );
}
