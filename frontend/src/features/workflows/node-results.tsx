/** 将本人回执按固定节点和 Episode 展示，不从编辑中的画布推断历史结果。 */
import { useState } from "react";
import type { Run, RunMode, RunStep } from "../../adapters/workflows/workflows";
import { runStatusText } from "./run-status";

/** 与画布运行操作对应的历史范围标签。 */
export const runModeText: Record<RunMode, string> = {
  all: "运行全部",
  node: "运行此节点",
  through: "运行至此",
};

/** 区分未执行、缓存复用与后台实际提交的步骤状态。 */
export function stepResultStatus(step: RunStep, run: Run) {
  if (step.reused) return "缓存复用";
  if (step.status === "COMPLETED") return "本次算出";
  if (step.status === "PENDING" && run.status === "FAILED") return "未执行";
  return runStatusText[step.status];
}

/** 卡片提示仅聚合本次回执，具体结果在节点属性中展开。 */
export function nodeResultNote(run: Run, id: string) {
  const steps = run.steps?.filter((step) => step.node_id === id) ?? [];
  if (!steps.length)
    return run.layout?.nodes.some((node) => node.id === id)
      ? "不在本次范围"
      : "";
  const episodes = Map.groupBy(steps, (step) => step.episode);
  const completed = [...episodes.values()].filter((group) =>
    group.every((step) => step.status === "COMPLETED"),
  );
  const reused = completed.filter((group) =>
    group.every((step) => step.reused),
  );
  const progress = "已完成 " + completed.length + " / " + episodes.size;
  if (steps.some((step) => step.status === "FAILED"))
    return "运行失败 · " + progress;
  return reused.length ? progress + " · 复用 " + reused.length : progress;
}

/** 默认查看第一条 Episode；切换时只展示该条已保存的数据。 */
export function NodeResults({ run, nodeID }: { run: Run; nodeID: string }) {
  const [chosen, setChosen] = useState<number>();
  const episodes = run.layout?.episodes ?? [];
  const episode =
    chosen !== undefined && episodes.includes(chosen) ? chosen : episodes[0];
  const steps = (run.steps ?? []).filter(
    (step) => step.node_id === nodeID && step.episode === episode,
  );
  if (episode === undefined) return null;
  return (
    <section className="workflow-node-results" aria-label="节点结果">
      <label>
        Episode 结果
        <select
          value={episode}
          onChange={(event) => setChosen(Number(event.target.value))}
        >
          {episodes.map((item) => (
            <option value={item} key={item}>
              Episode {item}
            </option>
          ))}
        </select>
      </label>
      {steps.length === 0 && <p>不在本次运行范围</p>}
      <ul>
        {steps.map((step) => (
          <li key={step.position}>
            <strong>{step.output?.field ?? step.operator_id}</strong>
            <small>
              {stepResultStatus(step, run)}
              {step.code && " · " + step.code}
            </small>
            {step.output && (
              <p>{step.output.text === "" ? "（空文本）" : step.output.text}</p>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}
