/** 编辑期间只改当前示范的副本，保存时仅提交本次时间轴。 */
import { useState } from "react";
import type {
  ActionSegment,
  PreviewSample,
} from "../../adapters/datasets/datasets";
import type { ReviewDraft } from "./use-result-review";
import { activeInstruction, startFrame } from "./episode-time";
import { actionValue, timelineEntry } from "./result-draft";

/** 输入框保留正在输入的秒数，预览仅消费合法区间。 */
type Selection = {
  list: ActionSegment[];
  index: number;
  start: string;
  end: string;
};

/** 为当前选段初始化原始精度的边界。 */
function selection(list: ActionSegment[], index: number): Selection {
  const current = list[index];
  return {
    list,
    index,
    start: String(current?.start ?? ""),
    end: String(current?.end ?? ""),
  };
}

/** 核对半开区间与相邻动作的边界，允许留白。 */
function rangeError(value: Selection, duration: number) {
  const { list, index, start, end } = value;
  if (!list[index]) {
    return "";
  }
  const min = Math.max(
    list[index - 1]?.end ?? 0,
    list[index].subtask_start ?? 0,
  );
  const max =
    list[index + 1]?.subtask_start ?? list[index + 1]?.start ?? duration;
  if (
    !start.trim() ||
    !end.trim() ||
    !Number.isFinite(Number(start)) ||
    !Number.isFinite(Number(end))
  ) {
    return "请填写起止秒数";
  }
  if (Number(start) < min || Number(end) > max) {
    return "可用范围为 " + min + " 至 " + max + " 秒，不能与相邻片段重叠";
  }
  if (Number(end) <= Number(start)) {
    return "结束时间须晚于开始时间";
  }
  return "";
}

/** 与服务端的 UTF-8 文本上限保持一致。 */
function segmentError(segment: ActionSegment) {
  const encoder = new TextEncoder();
  if (
    (!segment.skill.trim() && !segment.subtask?.trim()) ||
    encoder.encode(segment.skill).length > 128
  ) {
    return "请填写子任务指令或动作名，动作名最多 128 字节";
  }
  if (!segment.description?.trim() && !segment.subtask?.trim()) {
    return "请填写子任务指令或动作说明";
  }
  if (
    encoder.encode(segment.description).length > 1024 ||
    encoder.encode(segment.subtask).length > 1024
  ) {
    return "指令和说明各最多 1024 字节";
  }
  return "";
}

/** 轨道、表单与列表共用同一个选段，定位播放不改变编辑对象。 */
export type TimelineEditor = {
  original: ActionSegment[];
  index: number;
  start: string;
  end: string;
  error: string;
  busy: boolean;
  failure: string;
  modified: boolean;
  canUndo: boolean;
  /** 修改选段并保留其他标注字段。 */
  patch: (fields: Partial<ActionSegment>) => void;
  /** 手输边界或从播放位置取值。 */
  bound: (side: "start" | "end", value: string) => void;
  /** 从列表或时间轴选择片段。 */
  select: (index: number) => void;
  /** 在未占用的区间内创建一段。 */
  create: (start: number, end?: number) => void;
  /** 移除选中区间与对应指令。 */
  remove: () => void;
  /** 恢复上一次修改前的状态。 */
  undo: () => void;
  /** 取消本次会话。 */
  cancel: () => void;
  /** 写入七牛并在成功后切换云端版本。 */
  finish: () => Promise<void>;
};

/** 以进入时的草稿为起点，取消或原样退出不修改其他示范。 */
export function useTimelineEditor(
  sample: PreviewSample,
  track: ActionSegment[],
  draft: ReviewDraft | undefined,
  time: number,
  onEditing?: (active: boolean) => void,
) {
  const [session, setSession] = useState<Selection>();
  const [history, setHistory] = useState<Selection[]>([]);
  const primary = timelineEntry(sample);
  const episode = sample.episode.episode_index;
  const duration = sample.episode.length / sample.episode.fps;
  const value = actionValue(primary.text);
  const list = session?.list ?? track;
  const index =
    session?.index ?? list.findIndex((s) => s.start <= time && time < s.end);
  const fps = sample.episode.fps;
  const current = list[index];
  const error = session
    ? rangeError(session, duration) ||
      (current && segmentError(current)) ||
      (current?.subtask?.trim() &&
        startFrame(current.start, fps) >= startFrame(current.end, fps) &&
        "动作区间至少需要覆盖一帧") ||
      ""
    : "";

  /** 初始化独立的动作时间轴副本。 */
  function begin() {
    const frame = Math.min(
      sample.episode.length - 1,
      Math.floor(time * fps + 1e-6),
    );
    const instruction = activeInstruction(list, frame, fps);
    // 从提前或延续区间进入时直接打开生效指令，观察区间内仍优先校对当前动作。
    setSession(
      selection(
        list,
        index < 0 && instruction ? list.indexOf(instruction) : index,
      ),
    );
    setHistory([]);
    onEditing?.(true);
  }
  /** 只回退本轮修改。 */
  function cancel() {
    setSession(undefined);
    setHistory([]);
    onEditing?.(false);
  }
  /** 保留有限次撤销，避免长文本编辑无限占用内存。 */
  function replace(next: Selection) {
    if (session) {
      setHistory((old) => [...old.slice(-49), session]);
      setSession(next);
    }
  }
  /** 只替换当前段的字段，保留未知的来源信息。 */
  function updated(fields: Partial<ActionSegment>) {
    return list.map((s, i) => (i === index ? { ...s, ...fields } : s));
  }
  /** 清除空指令并保留观察描述与来源，未修改时不创建重复版本。 */
  const segments = list.map((s) => {
    if (s.subtask === undefined || s.subtask.trim()) {
      return s;
    }
    const next = { ...s };
    delete next.subtask;
    delete next.subtask_start;
    return next;
  });
  const modified =
    !!session && JSON.stringify(segments) !== JSON.stringify(track);
  /** 等待云端回执，失败时留下全部输入与重试入口。 */
  async function finish() {
    if (!draft || draft.busy || !value || !modified || error) {
      return;
    }
    const invalid = list.findIndex((s) => segmentError(s));
    if (invalid >= 0) {
      setSession(selection(list, invalid));
      return;
    }
    const text = JSON.stringify({ ...value, segments });
    const saved = await draft.saveTimeline(
      { episode, id: primary.id, text, input_revision: sample.input_revision },
      segments[index]?.start ?? time,
    );
    if (saved) {
      cancel();
    }
  }
  const editor: TimelineEditor | undefined = session
    ? {
        original: track,
        index,
        start: session.start,
        end: session.end,
        error,
        busy: !!draft?.busy,
        failure: draft?.error ?? "",
        modified,
        canUndo: !!history.length,
        cancel,
        finish,
        select(i) {
          if (!error) {
            setSession(selection(list, i));
          }
        },
        patch(fields) {
          if (fields.subtask !== undefined && !fields.subtask.trim()) {
            fields = { ...fields, subtask_start: undefined };
          }
          replace({ ...session, list: updated(fields) });
        },
        bound(side, input) {
          const next = { ...session, [side]: input };
          if (!rangeError(next, duration)) {
            next.list = updated({
              start: Number(next.start),
              end: Number(next.end),
            });
          }
          replace(next);
        },
        remove() {
          replace(
            selection(
              list.filter((_, i) => i !== index),
              -1,
            ),
          );
        },
        undo() {
          if (history.length) {
            setSession(history[history.length - 1]);
            setHistory(history.slice(0, -1));
          }
        },
        create(start, end) {
          if (
            error ||
            list.length >= 128 ||
            start < 0 ||
            start >= duration ||
            list.some(
              (s) => (s.subtask_start ?? s.start) <= start && s.end > start,
            )
          ) {
            return;
          }
          const i = list.filter((s) => s.end <= start).length;
          const stop = Math.min(
            end ?? duration,
            list[i]?.subtask_start ?? list[i]?.start ?? duration,
          );
          if (stop <= start) {
            return;
          }
          const next = list.slice();
          next.splice(i, 0, {
            start,
            end: stop,
            skill: "",
            description: "",
          });
          replace(selection(next, i));
        },
      }
    : undefined;
  return {
    editor,
    list,
    begin: draft && value ? begin : undefined,
  };
}
