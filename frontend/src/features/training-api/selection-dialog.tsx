/** 归并以原始示范为单位。弹窗只确认预检方案，不删除共享登记或提早发布。 */
import { useState } from "react";
import { Modal } from "../../components/modal";
import type { Plan } from "../../adapters/training-api/training";

/** 显示被合并的来源、唯一示范总量和移除的副本数，保留所有独有示范。 */
export function SelectionDialog({
  plan,
  cancel,
  resolve,
}: {
  plan: Plan;
  /** 退回修改所选来源。 */
  cancel: () => void;
  /** 接受本次合并方案，进入固化前确认。 */
  resolve: (choices: Record<string, string>) => void;
}) {
  const q = plan.quality;
  const [choices, setChoices] = useState<Record<string, string>>({});
  const conflicts = plan.timeline_conflicts ?? [];
  const incomplete = conflicts.some((entry) => !choices[entry.sample_id]);
  return (
    <Modal
      className="training-conflicts"
      title="合并重复示范？"
      description="同一条录制只训练一次。保留所有独有示范和各来源的标注，原数据集不变。"
      onClose={cancel}
      footer={
        <>
          <button onClick={cancel} data-initial-focus>
            返回修改
          </button>
          <button
            className="primary"
            disabled={incomplete}
            onClick={() => resolve(choices)}
          >
            去重并合并
          </button>
        </>
      }
    >
      <div className="training-summary">
        <span>
          原始示范<strong>{q.total + q.removed} 条</strong>
        </span>
        <span>
          去除副本<strong>{q.removed} 条</strong>
        </span>
        <span>
          合并后<strong>{q.total} 条</strong>
        </span>
      </div>
      <div className="training-versions">
        {plan.overlaps?.map((group) => (
          <div key={group.aliases.join()}>
            <strong>{group.count} 条示范被以下来源共用</strong>
            {plan.sources
              .filter((source) => group.aliases.includes(source.alias))
              .map((source) => (
                <p className="muted" key={source.alias}>
                  {source.alias} · {source.display_name}
                </p>
              ))}
          </div>
        ))}
      </div>
      {conflicts.map((entry) => (
        <label key={entry.sample_id}>
          示范 {entry.sample_id.slice(-8)} 的动作主轨
          <select
            value={choices[entry.sample_id] ?? ""}
            onChange={(event) =>
              setChoices({
                ...choices,
                [entry.sample_id]: event.currentTarget.value,
              })
            }
          >
            <option value="">请选择保留的主轨</option>
            {entry.options.map((opt) => (
              <option key={opt.alias} value={opt.alias}>
                {opt.alias} · 示范 {opt.position} ·{" "}
                {opt.cleared ? "明确清空" : opt.steps + " 段动作"}
              </option>
            ))}
          </select>
        </label>
      ))}
      <p className="muted">
        每条示范只保留一条训练主轨。其他来源的标注保留供复核，下一步核对质量和划分后再发布。
      </p>
    </Modal>
  );
}
