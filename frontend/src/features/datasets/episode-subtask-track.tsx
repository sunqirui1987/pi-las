/** 独立显示持续指令，保持动作观察的起止时间不变。 */
import type { ActionSegment } from "../../adapters/datasets/datasets";
import {
  activeInstruction,
  instructionFrame,
  startFrame,
} from "./episode-time";
import type { TimelineEditor } from "./use-timeline-editor";

/** 区间统一为零基半开帧号，展示时再转成从 1 开始的闭区间。 */
function instructionSpans(
  segments: ActionSegment[],
  length: number,
  fps: number,
) {
  const spans = segments.flatMap((segment, index) => {
    if (!segment.subtask?.trim()) return [];
    return [
      {
        index,
        text: segment.subtask.trim(),
        start: instructionFrame(segment, fps),
        observed: startFrame(segment.start, fps),
        stop: startFrame(segment.end, fps),
        end: length,
      },
    ];
  });
  for (let i = 1; i < spans.length; i++) spans[i - 1].end = spans[i].start;
  return spans;
}

/** 只在新旧指令的切换点比对文本，长示范也无需展开逐帧数组。 */
function changedFrames(
  before: ActionSegment[],
  after: ActionSegment[],
  length: number,
  fps: number,
) {
  const edges = new Set([0, length]);
  for (const s of [...before, ...after])
    if (s.subtask?.trim()) edges.add(instructionFrame(s, fps));
  const sorted = [...edges].sort((a, b) => a - b);
  const ranges: { start: number; end: number }[] = [];
  for (let i = 1; i < sorted.length; i++) {
    const start = sorted[i - 1],
      end = sorted[i];
    if (
      activeInstruction(before, start, fps)?.subtask?.trim() ===
      activeInstruction(after, start, fps)?.subtask?.trim()
    )
      continue;
    const last = ranges.at(-1);
    if (last?.end === start) last.end = end;
    else ranges.push({ start, end });
  }
  return ranges;
}

type Props = {
  segments: ActionSegment[];
  length: number;
  frame: number;
  fps: number;
  editor?: TimelineEditor;
  onSeek: (seconds: number) => void;
};

/** 播放光标始终跟随实际生效指令，选段只影响表单。 */
export function SubtaskTrack({
  segments,
  length,
  frame,
  fps,
  editor,
  onSeek,
}: Props) {
  const spans = instructionSpans(segments, length, fps);
  const missing = spans[0]?.start ?? length;
  const current = spans.find((s) => s.start <= frame && frame < s.end);
  const changes = editor?.modified
    ? changedFrames(editor.original, segments, length, fps)
    : [];
  const tails = spans.filter((s) => s.end > s.stop);
  const tail = tails.find((s) => s.stop > frame) ?? tails[0];
  const extended = tails.reduce((sum, s) => sum + s.end - s.stop, 0);
  const coverage = Math.floor((1000 * (length - missing)) / length) / 10;
  const unmarked = segments.flatMap((s, i) =>
    s.skill && !s.subtask?.trim() ? [i] : [],
  );
  const next =
    unmarked.find((i) => startFrame(segments[i].start, fps) > frame) ??
    unmarked[0];
  function locate(at: number, index: number) {
    editor?.select(index);
    onSeek(at / fps);
  }
  return (
    <section className="subtask-track" aria-label="连续子任务指令">
      <div className="subtask-status">
        <strong>子任务</strong>
        <span>
          覆盖 {coverage}% · {length - missing}/{length} 帧
        </span>
        {missing > 0 && (
          <button
            type="button"
            onClick={() => locate(0, segments.length ? 0 : -1)}
          >
            {spans.length ? "前 " + missing + " 帧仅用总任务" : "首帧尚无指令"}
          </button>
        )}
        {next !== undefined && (
          <button
            type="button"
            title="逐段核对是否需要新指令，留空会沿用上一条"
            onClick={() => locate(startFrame(segments[next].start, fps), next)}
          >
            {unmarked.length} 段动作未写指令
          </button>
        )}
        {tail && (
          <button
            type="button"
            title="跳到下一处动作结束后仍生效的指令"
            onClick={() => locate(tail.stop, tail.index)}
          >
            延续 {extended} 帧
          </button>
        )}
      </div>
      <div className="subtask-strip">
        {missing > 0 && (
          <button
            type="button"
            className="subtask-empty"
            style={{ width: (100 * missing) / length + "%" }}
            aria-label={"第 1–" + missing + " 帧使用总任务"}
            onClick={() => locate(0, segments.length ? 0 : -1)}
          >
            总任务
          </button>
        )}
        {spans.map((s) => {
          const label = "第 " + (s.start + 1) + "–" + s.end + " 帧 · " + s.text;
          return (
            <button
              type="button"
              key={s.index}
              aria-current={s === current || undefined}
              aria-label={label}
              title={label}
              style={{
                left: (100 * s.start) / length + "%",
                width: (100 * (s.end - s.start)) / length + "%",
              }}
              onClick={() => locate(s.start, s.index)}
            >
              {s.observed > s.start && (
                <i
                  style={{
                    left: 0,
                    width:
                      (100 * (s.observed - s.start)) / (s.end - s.start) + "%",
                  }}
                />
              )}
              {s.stop < s.end && (
                <i
                  style={{
                    right: 0,
                    width: (100 * (s.end - s.stop)) / (s.end - s.start) + "%",
                  }}
                />
              )}
              <span>{s.text}</span>
            </button>
          );
        })}
      </div>
      {current && (
        <div className="subtask-current">
          <span>
            {frame < current.observed
              ? "提前生效"
              : frame >= current.stop
                ? "动作结束后延续"
                : "生效中"}{" "}
            · 第 {current.start + 1}–{current.end} 帧
          </span>{" "}
          {current.text}
        </div>
      )}
      {!!changes.length && (
        <div className="subtask-status">
          指令变更
          {changes.map(({ start, end }) => (
            <button
              type="button"
              key={start}
              onClick={() => onSeek(start / fps)}
            >
              第 {start + 1}–{end} 帧
            </button>
          ))}
        </div>
      )}
    </section>
  );
}
