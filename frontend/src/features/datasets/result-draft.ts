/** 结果校对草稿的复合键和时间轴投影。未保存的修改不改变服务端快照。 */
import type {
  ActionSegment,
  Correction,
  PreviewSample,
} from "../../adapters/datasets/datasets";

/** 所有标注以 Episode 和步骤的复合键独立修改。 */
export function changeKey(episode: number, id: string) {
  return JSON.stringify([episode, id]);
}

/** 仅对形态明确的动作时间轴启用可视化编辑，保留自定义输出原文。 */
export function actionValue(
  text: string,
): { segments: ActionSegment[]; task_description: string } | undefined {
  try {
    const v = JSON.parse(text);
    if (
      typeof v?.task_description === "string" &&
      Array.isArray(v.segments) &&
      v.segments.every(
        (s: ActionSegment) =>
          typeof s?.skill === "string" && typeof s.description === "string",
      )
    )
      return v;
  } catch {
    return undefined;
  }
}

/** 与发布时保持一致，采用最后一个未删除动作输出。输入尚不完整时避免向播放器传入无效时间。 */
export function reviewTimeline(
  sample: PreviewSample,
  changes?: Record<string, Correction>,
) {
  const original = sample.episode.action_segments;
  if (!changes) return original;
  let matched = false;
  let track = original;
  for (const entry of sample.annotations ?? []) {
    if (entry.kind ? entry.kind !== "actions" : !actionValue(entry.text))
      continue;
    if (!matched) track = [];
    matched = true;
    const change = changes[changeKey(sample.episode.episode_index, entry.id)];
    if (change?.remove) continue;
    const result = actionValue(change?.text ?? entry.text);
    const duration = sample.episode.length / sample.episode.fps;
    if (
      !result ||
      !result.segments.every(
        (s) =>
          Number.isFinite(s.start) &&
          Number.isFinite(s.end) &&
          s.start >= 0 &&
          s.end > s.start &&
          s.end <= duration,
      )
    )
      return original;
    track = result.segments;
  }
  return track;
}
