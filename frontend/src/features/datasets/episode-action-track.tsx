/** 以颜色和名称展示连续动作，使用时间轴相同的相对时间进行定位。 */
import type { ActionSegment } from "../../adapters/datasets/datasets";
import { ChevronRight, ScanLine } from "lucide-react";
import { useState, type PointerEvent } from "react";
import type { TimelineEditor } from "./use-timeline-editor";
import { SubtaskTrack } from "./episode-subtask-track";
import { activeInstruction, clock, instructionFrame } from "./episode-time";

/** 动作轨道消费已由索引校验的区间和当前播放位置。 */
type ActionTrackProps = {
  source?: string;
  instructions: number;
  segments: ActionSegment[];
  duration: number;
  fps: number;
  editor?: TimelineEditor;
  /** 暂停回放以便逐帧定位。 */
  onPause?: () => void;
  /** 限定试播范围。 */
  onTrial?: (start: number, end: number) => void;
  time: number;
  /** 定位到指定的相对秒数。 */
  onSeek: (seconds: number) => void;
};

/** 仅按本轨实际出现的动作名分配颜色，无动作名的指令段独立编号。 */
const actionColors = [
  "blue",
  "amber",
  "deep",
  "green",
  "violet",
  "teal",
  "rose",
  "indigo",
  "ochre",
  "slate",
];

/** 编号与图例绑定，使短色块和重复动作也能辨认。 */
type ActionLabel = { number: number; label: string; color: string };

/** 展示片段的起止时间，供当前段说明和键盘导航使用。 */
function actionRange(segment: ActionSegment) {
  return clock(segment.start, true) + "–" + clock(segment.end, true);
}

/** 用片段真实起止时间绘制可跳转色块，空档保留在对应位置。 */
export function EpisodeActionTrack({
  source,
  instructions,
  segments,
  duration,
  fps,
  editor,
  onPause,
  onTrial,
  time,
  onSeek,
}: ActionTrackProps) {
  const current = editor
    ? segments[editor.index]
    : segments.find(({ start, end }) => time >= start && time < end);
  const frameNumber = Math.min(
    Math.round(duration * fps) - 1,
    Math.floor(time * fps + 1e-6),
  );
  const instruction = activeInstruction(segments, frameNumber, fps);
  const labels = new Map<string | number, ActionLabel>();
  const entries = segments.map((segment, index) => {
    const key = segment.skill || index;
    let action = labels.get(key);
    if (!action) {
      action = {
        label: segment.skill,
        color: actionColors[labels.size % actionColors.length],
        number: labels.size + 1,
      };
      labels.set(key, action);
    }
    const range = actionRange(segment);
    const title = [
      range,
      action.label,
      segment.subtask?.trim(),
      segment.description,
    ]
      .filter(Boolean)
      .join(" · ");
    return { segment, action, range, title };
  });
  const active = entries.find(({ segment }) => segment === current);
  const [drag, setDrag] = useState<{
    side: "start" | "end" | "new";
    from: number;
    to: number;
  }>();
  const frame = Math.min(duration, Math.floor(time * fps + 1e-6) / fps);
  const available =
    frame < duration &&
    segments.length < 128 &&
    !segments.some(
      (s) => (s.subtask_start ?? s.start) <= frame && frame < s.end,
    );
  /** 按帧定位，拖动时不允许越过当前空档或相邻片段。 */
  function point(event: PointerEvent<HTMLDivElement>) {
    const rect = event.currentTarget.getBoundingClientRect();
    return Math.max(
      0,
      Math.min(
        duration,
        Math.round(
          ((event.clientX - rect.left) / rect.width) * duration * fps,
        ) / fps,
      ),
    );
  }
  /** 空白处短按只定位，拖出有效范围才创建区间。 */
  function startDrag(event: PointerEvent<HTMLDivElement>) {
    if (
      !editor ||
      event.button !== 0 ||
      !(event.target instanceof HTMLElement)
    ) {
      return;
    }
    const side = event.target.dataset.edge;
    if (
      side !== "start" &&
      side !== "end" &&
      (event.target !== event.currentTarget ||
        editor.error ||
        segments.length >= 128)
    ) {
      return;
    }
    event.preventDefault();
    onPause?.();
    event.currentTarget.setPointerCapture(event.pointerId);
    const from = point(event);
    setDrag({
      side: side === "start" || side === "end" ? side : "new",
      from,
      to: from,
    });
  }
  /** 拖动只显示预选框，释放时合并为一次撤销记录。 */
  function moveDrag(event: PointerEvent<HTMLDivElement>, done: boolean) {
    if (!drag || !editor) {
      return;
    }
    let min = 0;
    let max = duration;
    if (drag.side === "new") {
      for (const s of segments) {
        if (s.end <= drag.from) {
          min = s.end;
        }
        if (s.start >= drag.from) {
          max = s.subtask_start ?? s.start;
          break;
        }
      }
    } else if (current) {
      min =
        drag.side === "start"
          ? Math.max(
              segments[editor.index - 1]?.end ?? 0,
              current.subtask_start ?? 0,
            )
          : Math.min(current.end, current.start + 1 / fps);
      max =
        drag.side === "end"
          ? (segments[editor.index + 1]?.subtask_start ??
            segments[editor.index + 1]?.start ??
            duration)
          : Math.max(current.start, current.end - 1 / fps);
    }
    const to = Math.min(max, Math.max(min, point(event)));
    onSeek(to);
    if (!done) {
      setDrag({ ...drag, to });
      return;
    }
    setDrag(undefined);
    if (drag.side !== "new") {
      editor.bound(drag.side, String(to));
      return;
    }
    if (drag.from === to) {
      editor.select(-1);
      return;
    }
    editor.create(Math.min(drag.from, to), Math.max(drag.from, to));
  }
  /** 编辑中锁定选段，校验失败时保留输入。 */
  function choose(index: number) {
    if (editor?.error) {
      return;
    }
    editor?.select(index);
    onSeek(segments[index].start);
  }
  let left = drag?.from ?? 0;
  let right = drag?.to ?? 0;
  if (current && drag?.side === "start") {
    left = current.end;
  }
  if (current && drag?.side === "end") {
    left = current.start;
  }
  return (
    <div className="dataset-action-row">
      <div
        className="dataset-action-track"
        data-editing={!!editor}
        role="group"
        aria-label="动作分段"
        onPointerDown={startDrag}
        onPointerMove={(e) => moveDrag(e, false)}
        onPointerUp={(e) => moveDrag(e, true)}
        onPointerCancel={() => setDrag(undefined)}
      >
        {!entries.length && (
          <span className="track-empty">
            {editor
              ? "拖动空白区域新建片段"
              : "暂无动作片段 · 子任务覆盖 0% · 使用总任务"}
          </span>
        )}
        {drag && (
          <span
            className="track-range"
            style={{
              left: (100 * Math.min(left, right)) / duration + "%",
              width: (100 * Math.abs(left - right)) / duration + "%",
            }}
          />
        )}
        {editor &&
          current &&
          (["start", "end"] as const).map((side) => (
            <span
              aria-hidden
              key={side}
              data-edge={side}
              title={side === "start" ? "拖动开始时间" : "拖动结束时间"}
              style={{ left: (100 * current[side]) / duration + "%" }}
            />
          ))}
        {entries.map(({ segment, action, title }, index) => (
          <button
            key={segment.start}
            type="button"
            className="dataset-action-segment"
            aria-label={title}
            aria-current={active?.segment === segment ? "true" : undefined}
            title={title}
            data-action-color={action.color}
            onClick={() => choose(index)}
            style={{
              left: (100 * segment.start) / duration + "%",
              width: (100 * (segment.end - segment.start)) / duration + "%",
            }}
          >
            <span className="dataset-action-segment-content" aria-hidden>
              <span className="dataset-action-number">{action.number}</span>
              <span className="dataset-action-segment-label">
                {action.label || segment.subtask?.trim()}
              </span>
            </span>
          </button>
        ))}
      </div>
      {(editor || entries.length > 0) && (
        <SubtaskTrack
          segments={segments}
          length={Math.round(duration * fps)}
          frame={frameNumber}
          fps={fps}
          editor={editor}
          onSeek={onSeek}
        />
      )}
      {editor && (
        <div className="timeline-fields">
          <div className="review-row">
            {active ? (
              <strong>
                {active.action.label && active.action.label + " · "}
                {active.range}
              </strong>
            ) : (
              <span className="muted">选择片段，或在空白处拖出新区间</span>
            )}
            {current && onTrial && (
              <button
                type="button"
                onClick={() => onTrial(current.start, current.end)}
              >
                试播片段
              </button>
            )}
            {available && (
              <button
                type="button"
                disabled={!!editor.error}
                onClick={() => {
                  onPause?.();
                  editor.create(frame);
                }}
              >
                从当前帧新建
              </button>
            )}
            {current && (
              <button type="button" className="danger" onClick={editor.remove}>
                删除片段
              </button>
            )}
          </div>
          {current && (
            <>
              <label key={editor.index}>
                子任务指令
                <input
                  autoFocus
                  placeholder="留空沿用上条指令，首条指令前使用总任务"
                  value={current.subtask ?? ""}
                  onChange={(e) =>
                    editor.patch({ subtask: e.currentTarget.value })
                  }
                />
              </label>
              {current.subtask?.trim() && (
                <div className="review-row">
                  <span>
                    指令从第 {instructionFrame(current, fps) + 1} 帧生效
                  </span>
                  {editor.index === 0 && instructionFrame(current, fps) > 0 && (
                    <button
                      type="button"
                      disabled={!!editor.error}
                      onClick={() => {
                        onSeek(0);
                        editor.patch({ subtask_start: 0 });
                      }}
                    >
                      从首帧生效
                    </button>
                  )}
                  {current.start > (segments[editor.index - 1]?.end ?? 0) && (
                    <button
                      type="button"
                      title="定位到上一段结束与本段动作开始之间"
                      disabled={
                        !!editor.error ||
                        frame < (segments[editor.index - 1]?.end ?? 0) ||
                        frame > current.start
                      }
                      onClick={() => editor.patch({ subtask_start: frame })}
                    >
                      从当前帧生效
                    </button>
                  )}
                  {current.subtask_start !== undefined && (
                    <button
                      type="button"
                      onClick={() => editor.patch({ subtask_start: undefined })}
                    >
                      跟随动作起点
                    </button>
                  )}
                </div>
              )}
              <div className="timeline-bounds">
                {(["start", "end"] as const).map((side) => (
                  <div key={side}>
                    <label>
                      {side === "start" ? "开始（秒）" : "结束（秒）"}
                      <input
                        type="number"
                        step="any"
                        value={editor[side]}
                        onChange={(e) =>
                          editor.bound(side, e.currentTarget.value)
                        }
                      />
                    </label>
                    <button
                      type="button"
                      aria-label={
                        side === "start" ? "设当前帧为开始" : "设当前帧为结束"
                      }
                      onClick={() => editor.bound(side, String(frame))}
                    >
                      取当前帧
                    </button>
                  </div>
                ))}
              </div>
              <details>
                <summary>动作名称与说明</summary>
                <label>
                  动作名称
                  <input
                    value={current.skill}
                    onChange={(e) =>
                      editor.patch({ skill: e.currentTarget.value })
                    }
                  />
                </label>
                <label>
                  动作说明
                  <input
                    value={current.description ?? ""}
                    onChange={(e) =>
                      editor.patch({ description: e.currentTarget.value })
                    }
                  />
                </label>
              </details>
            </>
          )}
          {editor.error && <span role="alert">{editor.error}</span>}
        </div>
      )}
      {entries.length > 0 && (
        <details className="dataset-action-list">
          <summary className="episode-disclosure">
            <ScanLine size={16} aria-hidden />
            动作时间轴
            <span>
              {entries.length} 段
              {instructions > 0 && " · " + instructions + " 段有子任务"}
            </span>
            {!editor && (
              <span className="action-now">
                {active?.action.label && (
                  <strong>{active.action.label} · </strong>
                )}
                {instruction ? (
                  <>子任务指令 · {instruction.subtask}</>
                ) : (
                  "使用总任务"
                )}
              </span>
            )}
            <ChevronRight size={16} aria-hidden />
          </summary>
          {!editor && (
            <div className="timeline-source muted">
              {source && <span>{source}</span>}
              {instruction ? (
                <span>
                  子任务从{" "}
                  {clock(instructionFrame(instruction, fps) / fps, true)} · 第{" "}
                  {instructionFrame(instruction, fps) + 1} 帧生效
                </span>
              ) : (
                !instructions && (
                  <span>自动生成子任务可运行「动作时序标注」。</span>
                )
              )}
            </div>
          )}
          <ol>
            {entries.map(({ segment, action, range }, index) => (
              <li key={segment.start}>
                <button
                  type="button"
                  aria-current={
                    active?.segment === segment ? "true" : undefined
                  }
                  onClick={() => choose(index)}
                >
                  <span
                    className="dataset-action-swatch"
                    data-action-color={action.color}
                    aria-hidden
                  >
                    {action.number}
                  </span>
                  <span>
                    {action.label && <strong>{action.label} </strong>}
                    <span className="dataset-action-time">{range}</span>
                    {segment.subtask?.trim() && (
                      <span className="dataset-action-description">
                        子任务 · {segment.subtask}
                      </span>
                    )}
                    {segment.description && (
                      <span className="dataset-action-description">
                        {segment.description}
                      </span>
                    )}
                  </span>
                </button>
              </li>
            ))}
          </ol>
        </details>
      )}
    </div>
  );
}
