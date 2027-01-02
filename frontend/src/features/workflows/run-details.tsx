/** 只读回执基于运行时的布局和步骤，独立于当前正在编辑的画布。 */
import { ArrowUpRight, CircleAlert, Database, ListChecks } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { workflowFailure } from "../../adapters/workflows/failure";
import type { Run, RunStep } from "../../adapters/workflows/workflows";
import { NodeResults } from "./node-results";
import { RunStatusLabel, RunTime } from "./run-fields";
import { runModeText, stepResultStatus, summarizeRun } from "./run-status";

/** 详情优先定位运行中或失败的节点，用户手选后不因刷新而跳转。 */
export function RunDetails({
  run,
  onNavigate,
}: {
  run: Run;
  /** 返回数据集前允许画布拦截离开操作。 */
  onNavigate?: (event: { preventDefault: () => void }) => void;
}) {
  const { done, total, focus } = summarizeRun(run);
  const [chosenNode, setChosenNode] = useState("");
  const nodes = run.layout?.nodes.filter((node) => !node.kind) ?? [];
  const inputNodes =
    run.layout?.nodes.filter((node) => node.kind === "input") ?? [];
  const nodeID =
    chosenNode || focus?.node_id || run.target_node_id || nodes[0]?.id;
  const failure = focus?.status === "FAILED" ? focus : undefined;
  const code = failure?.code || run.code;
  const reason = code && workflowFailure(code, false, failure);
  return (
    <section className="run-details" aria-label="运行详情">
      <header className="run-summary" data-status={run.status}>
        <div className="run-summary-row">
          <div>
            <div className="run-summary-title">
              <h2>{runModeText[run.mode]}</h2>
              <RunStatusLabel status={run.status} />
            </div>
            <RunTime value={run.started_at} />
          </div>
          <div className="run-datasets">
            {run.input_dataset_id && (
              <Link
                href={"/datasets/" + run.input_dataset_id}
                onNavigate={onNavigate}
              >
                <Database size={14} aria-hidden />
                输入数据集
                <ArrowUpRight size={14} aria-hidden />
              </Link>
            )}
            {Object.entries(run.inputs ?? {}).map(([node, id], index) => (
              <Link key={node} href={"/datasets/" + id} onNavigate={onNavigate}>
                <Database size={14} aria-hidden />
                输入数据集{" "}
                {inputNodes.length
                  ? inputNodes.findIndex((n) => n.id === node) + 2
                  : index + 2}
                <ArrowUpRight size={14} aria-hidden />
              </Link>
            ))}
            {run.result_dataset_id && (
              <Link
                href={"/datasets/" + run.result_dataset_id}
                onNavigate={onNavigate}
              >
                查看结果数据集
                <ArrowUpRight size={14} aria-hidden />
              </Link>
            )}
            {run.result_dataset_deleted && <span>结果数据集已删除</span>}
          </div>
        </div>
        {run.layout && (
          <div className="run-summary-row run-progress-text">
            <span>
              {total
                ? `已完成 ${done} / ${total} 步`
                : run.inputs
                  ? "合并发布"
                  : "输入直连输出"}
            </span>
            <span>{run.layout.episodes.length} 条 Episode</span>
          </div>
        )}
        {total > 0 && (
          <progress aria-label="已完成的算子步骤" max={total} value={done} />
        )}
      </header>
      {code && (
        <div className="run-failure" role="status">
          <CircleAlert size={17} aria-hidden />
          <div>
            <strong>
              {failure
                ? `${failure.node_name} · Episode ${failure.episode}`
                : "运行失败"}
            </strong>
            <p>{reason}</p>
            {reason !== code && <code>{code}</code>}
          </div>
        </div>
      )}
      {nodeID && (
        <div className="run-node">
          <label>
            工作节点
            <select
              value={nodeID}
              onChange={(event) => setChosenNode(event.target.value)}
            >
              {nodes.map((node, index) => (
                <option value={node.id} key={node.id}>
                  {index + 1}. {node.name} · v{node.version}
                </option>
              ))}
            </select>
          </label>
          <NodeResults
            key={nodeID}
            run={run}
            nodeID={nodeID}
            reportedPosition={failure?.position}
          />
        </div>
      )}
      {!!run.steps?.length && <RunSteps steps={run.steps} run={run} />}
    </section>
  );
}

/** 按原始执行顺序展开全部检查点，避免长结果遮住常用的单条查看入口。 */
function RunSteps({ steps, run }: { steps: RunStep[]; run: Run }) {
  return (
    <details className="run-steps">
      <summary>
        <ListChecks size={16} aria-hidden />
        全部步骤（{steps.length}）
      </summary>
      <div className="table-scroll">
        <table className="collection-table">
          <thead>
            <tr>
              <th>工作节点</th>
              <th>Episode</th>
              <th>算子</th>
              <th>状态</th>
            </tr>
          </thead>
          <tbody>
            {steps.map((step) => (
              <tr key={step.position}>
                <td>{step.node_name}</td>
                <td>
                  {step.episode}
                  {step.window_end && (
                    <small>
                      {" "}
                      · {(step.window_start ?? 0).toFixed(1)}–
                      {step.window_end.toFixed(1)} 秒
                    </small>
                  )}
                </td>
                <td>{step.operator_id}</td>
                <td
                  data-state={step.status}
                  title={step.code && workflowFailure(step.code, true, step)}
                >
                  {stepResultStatus(step, run)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </details>
  );
}
