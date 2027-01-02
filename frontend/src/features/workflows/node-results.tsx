/** 只渲染原运行中的节点结果，手动选中 Episode 后不因轮询改变选择。 */
import { workflowFailure } from "../../adapters/workflows/failure";
import { useState } from "react";
import type { Run } from "../../adapters/workflows/workflows";
import { activeEpisode, groupSteps, stepResultStatus } from "./run-status";

/** 展开结构化标注便于阅读，原始文本和数值精度保持不变。 */
function readableValue(text: string) {
  if (!text) return "（空文本）";
  if (text.trim() === "[]") return "无匹配项";
  if (!/^[\s]*[\[{]/.test(text)) return text;
  try {
    // 仅在重新编码不丢失数字或字段时展示缩进后的 JSON。
    const parsed: unknown = JSON.parse(text);
    if (JSON.stringify(parsed) === text.trim())
      return JSON.stringify(parsed, null, 2);
  } catch {
    // 以括号开头的普通文本也是合法算子输出。
    return text;
  }
  return text;
}

/** 步骤状态直接来自所选条目，未执行时不展示空结果。 */
export function NodeResults({
  run,
  nodeID,
  reportedPosition,
}: {
  run: Run;
  nodeID: string;
  /** 独立回执已展示的失败原因，节点内仅补充其他错误。 */
  reportedPosition?: number;
}) {
  const [chosen, setChosen] = useState<number>();
  const steps = (run.steps ?? []).filter((step) => step.node_id === nodeID);
  const groups = groupSteps(steps, "episode");
  const episode = activeEpisode(steps, chosen);
  if (!run.layout && !steps.length) {
    return <p role="status">正在读取运行步骤…</p>;
  }
  if (episode === undefined) {
    return <p>本次运行未包含此节点。</p>;
  }
  const selected = groups.get(episode) ?? [];
  const failedIndex = selected.findIndex(
    (step) => step.status === "FAILED" && step.code,
  );
  const failureCode = selected[failedIndex]?.code;
  const live = run.status === "RUNNING" || run.status === "PENDING";
  return (
    <section className="workflow-node-results" aria-label="节点结果">
      <div className="workflow-episode-choice">
        <label>
          查看 Episode
          <select
            value={episode}
            onChange={(event) => setChosen(Number(event.target.value))}
          >
            {[...groups].map(([id, items]) => {
              const current =
                items.find((step) => step.status !== "COMPLETED") ??
                items[items.length - 1];
              return (
                <option key={id} value={id}>
                  Episode {id} · {stepResultStatus(current, run)}
                </option>
              );
            })}
          </select>
        </label>
        {live && chosen !== undefined && (
          <button type="button" onClick={() => setChosen(undefined)}>
            跟随进度
          </button>
        )}
      </div>
      {failureCode && selected[failedIndex].position !== reportedPosition && (
        <p role="status" className="workflow-step-error">
          {selected.length > 1 && "步骤 " + (failedIndex + 1) + " · "}
          {workflowFailure(failureCode, true, selected[failedIndex])}
        </p>
      )}
      <ul>
        {selected.map((step, index) => (
          <li key={step.position}>
            <div className="workflow-step-state" data-state={step.status}>
              <strong title={step.operator_id}>
                {selected.length > 1 ? "步骤 " + (index + 1) : step.node_name}
              </strong>
              <span>{stepResultStatus(step, run)}</span>
            </div>
            {selected.length > 1 && <small>{step.operator_id}</small>}
            {step.window_end && (
              <small>
                {(step.window_start ?? 0).toFixed(1)}–
                {step.window_end.toFixed(1)} 秒 ·{" "}
                {step.partial ? "分段" : "汇总"}
              </small>
            )}
            {step.output && (
              <>
                <small>输出字段 · {step.output.field}</small>
                <pre>{readableValue(step.output.text)}</pre>
              </>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}
