/** 工作流标注在详情弹窗内查看和校对，原文仅按需展示。 */
import { clock } from "./episode-time";
import { objectValue, ObjectAnnotations } from "./object-annotations";
import { useState } from "react";
import type { WorkflowAnnotation } from "../../adapters/datasets/datasets";
import type { ReviewDraft } from "./use-result-review";
import { changeKey, actionValue } from "./result-draft";

/** 校对面板消费外部草稿和播放器意图。 */
type Props = {
  entry: WorkflowAnnotation;
  readOnly?: boolean;
  /** 用户主动选择候选步骤后，打开主轨草稿供逐段核对。 */
  adoptSOP?: (segments: ReviewWindow[]) => void;
  episode: number;
  duration: number;
  draft?: ReviewDraft;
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

/** 动作与 SOP 共用相对秒数，只有动作时序带技能名称。 */
type ReviewWindow = {
  start: number;
  end: number;
  description: string;
  skill?: string;
  subtask?: string;
};

/** 已声明的候选 SOP 只包含时间和说明，写回时保留额外字段。 */
function sopValue(
  text: string,
): { segments: ReviewWindow[]; task_description?: never } | undefined {
  try {
    const parsed = JSON.parse(text);
    if (
      Array.isArray(parsed?.segments) &&
      parsed.segments.every(
        (segment: ReviewWindow) =>
          typeof segment?.description === "string" &&
          segment.skill === undefined,
      )
    ) {
      return parsed;
    }
  } catch {
    return undefined;
  }
}

/** 展开一条标注进行编辑，修改后可以对照或撤销。 */
export function AnnotationReview({
  entry,
  readOnly,
  adoptSOP,
  episode,
  duration,
  draft,
  seek,
}: Props) {
  const key = changeKey(episode, entry.id);
  const change = draft?.changes[key];
  const [edit, setEdit] = useState(false);
  const text = change?.text ?? entry.text;
  const sop =
    entry.kind === "sop" || entry.operator_id === "embodied_sop_timeline";
  const actions = sop ? sopValue(text) : actionValue(text);
  const objects = actions ? undefined : objectValue(text);
  const [more, setMore] = useState(false);
  let title = entry.field;
  if (actions) {
    title = sop ? "候选 SOP" : "动作时序";
  } else if (objects) {
    title = "物品识别";
  }

  /** 提交本地变更时保留原字段身份。 */
  function update(value: string | null | undefined) {
    draft?.update(episode, entry.id, value === entry.text ? undefined : value);
  }
  /** 通过全量序列化保留未编辑的描述与分段字段。 */
  function segments(list: ReviewWindow[]) {
    update(JSON.stringify({ ...actions, segments: list }));
  }
  /** 更新本条单个区间。 */
  function patch(i: number, fields: Partial<ReviewWindow>) {
    if (actions) {
      segments(
        actions.segments.map((s, index) =>
          i === index ? { ...s, ...fields } : s,
        ),
      );
    }
  }
  return (
    <fieldset
      className="annotation-edit"
      disabled={draft?.busy}
      aria-label={title}
    >
      <div className="review-row">
        <div className="annotation-title">
          <strong>{title}</strong>
          <small>{entry.node}</small>
        </div>
        {change && (
          <span className="pill">{change.remove ? "待删除" : "未保存"}</span>
        )}
        {change && !readOnly && (
          <button
            type="button"
            onClick={() => {
              update(undefined);
              setEdit(false);
            }}
          >
            恢复原值
          </button>
        )}
        {draft && !readOnly && !change?.remove && (
          <button type="button" onClick={() => setEdit(!edit)}>
            {edit ? "预览草稿" : "校对"}
          </button>
        )}
        {!change?.remove && (
          <button
            type="button"
            aria-expanded={more}
            onClick={() => setMore(!more)}
          >
            更多
          </button>
        )}
      </div>
      {more && !change?.remove && (
        <div className="annotation-more">
          <details>
            <summary>查看原文</summary>
            <pre>{format(text)}</pre>
          </details>
          {draft && !readOnly && (
            <button
              className="danger"
              type="button"
              onClick={() => {
                update(null);
                setMore(false);
                setEdit(false);
              }}
            >
              移除标注
            </button>
          )}
        </div>
      )}
      {change && (
        <details>
          <summary>对照原始输出</summary>
          <pre>{format(entry.text)}</pre>
        </details>
      )}
      {!change?.remove && objects && (
        <ObjectAnnotations
          value={objects}
          edit={edit}
          seek={seek}
          onChange={update}
        />
      )}
      {!change?.remove && !edit && actions && (
        <>
          {!sop && <p>{actions.task_description}</p>}
          {sop && adoptSOP && actions.segments.length > 0 && (
            <button type="button" onClick={() => adoptSOP(actions.segments)}>
              复制到时间轴编辑
            </button>
          )}
          {!actions.segments.length && <p className="muted">暂无动作分段。</p>}
          {actions.segments.map((segment, i) => (
            <div key={i} className="annotation-item">
              <div className="review-row">
                <strong>{segment.skill || "步骤 " + (i + 1)}</strong>
                {Number.isFinite(segment.start) &&
                  Number.isFinite(segment.end) && (
                    <button
                      className="annotation-time"
                      type="button"
                      onClick={() => seek(segment.start)}
                    >
                      {clock(segment.start, true)} – {clock(segment.end, true)}
                    </button>
                  )}
              </div>
              {segment.description && <p>{segment.description}</p>}
              {!sop && segment.subtask && <p>子任务指令 · {segment.subtask}</p>}
            </div>
          ))}
        </>
      )}
      {!change?.remove && !edit && !objects && !actions && (
        <p>
          {/^[\s]*[\[{]/.test(text)
            ? "请在「更多」中查看此标注的原文。"
            : text || "无输出"}
        </p>
      )}
      {!change?.remove &&
        edit &&
        !objects &&
        (actions ? (
          <div className="review-segments">
            {!sop && (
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
            )}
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
                  {!sop && (
                    <label>
                      动作
                      <input
                        value={segment.skill}
                        onChange={(e) => patch(i, { skill: e.target.value })}
                      />
                    </label>
                  )}
                </div>
                {!sop && (
                  <label>
                    子任务指令（可选）
                    <input
                      value={segment.subtask ?? ""}
                      placeholder="例如，夹起蓝色方块"
                      onChange={(e) => patch(i, { subtask: e.target.value })}
                    />
                  </label>
                )}
                <label>
                  {sop ? "步骤说明" : "动作说明"}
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
                    ...(sop ? {} : { skill: "Subtask" }),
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
