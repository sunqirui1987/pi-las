/** 工作流标注的同屏校对，动作段可定位到视频，其他结构化值保留 JSON。 */
import { useState } from "react";
import type {
  ActionSegment,
  WorkflowAnnotation,
} from "../../adapters/datasets/datasets";
import type { ReviewDraft } from "./use-result-review";
import { changeKey, actionValue } from "./result-draft";

/** 校对面板消费外部草稿和播放器意图。 */
type Props = {
  entry: WorkflowAnnotation;
  episode: number;
  duration: number;
  draft: ReviewDraft;
  /** 跳到指定秒数。 */
  seek: (at: number) => void;
};

/** 将可解析的 JSON 展开缩进；普通文本原样显示。 */
function format(text: string) {
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
}

/** 展开一条标注进行编辑，修改后可以对照或撤销。 */
export function AnnotationReview({
  entry,
  episode,
  duration,
  draft,
  seek,
}: Props) {
  const key = changeKey(episode, entry.id);
  const change = draft.changes[key];
  const [edit, setEdit] = useState(false);
  const text = change?.text ?? entry.text;
  const actions = actionValue(text);
  /** 提交本地变更时保留原字段身份。 */
  function update(value: string | null | undefined) {
    draft.update(episode, entry.id, value === entry.text ? undefined : value);
  }
  /** 通过全量序列化保留未编辑的描述与分段字段。 */
  function segments(list: ActionSegment[]) {
    update(JSON.stringify({ ...actions, segments: list }));
  }
  /** 更新本条单个区间。 */
  function patch(i: number, fields: Partial<ActionSegment>) {
    if (actions)
      segments(
        actions.segments.map((s, index) =>
          i === index ? { ...s, ...fields } : s,
        ),
      );
  }
  return (
    <fieldset className="annotation-edit" disabled={draft.busy}>
      <legend>
        {entry.node} · {entry.field}
      </legend>
      <div className="review-row">
        {change && (
          <span className="pill">{change.remove ? "待删除" : "已修改"}</span>
        )}
        {!change?.remove && (
          <button type="button" onClick={() => setEdit(!edit)}>
            {edit ? "收起" : "校对"}
          </button>
        )}
        {change && (
          <button type="button" onClick={() => update(undefined)}>
            恢复原值
          </button>
        )}
        {!change?.remove && (
          <button type="button" onClick={() => update(null)}>
            移除标注
          </button>
        )}
      </div>
      {change && (
        <details>
          <summary>对照原始输出</summary>
          <pre>{format(entry.text)}</pre>
        </details>
      )}
      {!change?.remove && !edit && <pre>{format(text)}</pre>}
      {!change?.remove &&
        edit &&
        (actions ? (
          <div className="review-segments">
            <label>
              任务描述
              <textarea
                value={actions.task_description}
                onChange={(e) =>
                  update(
                    JSON.stringify({
                      ...actions,
                      task_description: e.target.value,
                    }),
                  )
                }
              />
            </label>
            {actions.segments.map((segment, i) => (
              <div className="review-segment" key={i}>
                <div className="review-row">
                  <button type="button" onClick={() => seek(segment.start)}>
                    定位第 {i + 1} 段
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      segments(
                        actions.segments.filter((_, index) => index !== i),
                      )
                    }
                  >
                    删除此段
                  </button>
                </div>
                <div className="review-time">
                  {(["start", "end"] as const).map((k) => (
                    <label key={k}>
                      {k === "start" ? "开始" : "结束"}（秒）
                      <input
                        type="number"
                        min={0}
                        max={duration}
                        step="any"
                        value={segment[k] ?? ""}
                        onChange={(e) =>
                          patch(i, { [k]: e.target.valueAsNumber })
                        }
                      />
                    </label>
                  ))}
                  <label>
                    动作
                    <input
                      value={segment.skill}
                      onChange={(e) => patch(i, { skill: e.target.value })}
                    />
                  </label>
                </div>
                <label>
                  动作说明
                  <input
                    value={segment.description}
                    onChange={(e) => patch(i, { description: e.target.value })}
                  />
                </label>
              </div>
            ))}
            <button
              type="button"
              onClick={() =>
                segments([
                  ...actions.segments,
                  {
                    start: actions.segments.at(-1)?.end ?? 0,
                    end: duration,
                    skill: "",
                    description: "",
                  },
                ])
              }
            >
              添加动作段
            </button>
          </div>
        ) : (
          <label>
            标注内容
            <textarea
              className="review-json"
              value={change?.text ?? format(entry.text)}
              onChange={(e) => update(e.target.value)}
            />
          </label>
        ))}
    </fieldset>
  );
}
