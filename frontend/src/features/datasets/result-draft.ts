/** 结果校对草稿的复合键和时间轴投影。未保存的修改不改变服务端快照。 */
import type {
  ActionSegment,
  Correction,
  PreviewSample,
  WorkflowAnnotation,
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
    if (typeof v?.task_description !== "string" || !Array.isArray(v.segments)) {
      return undefined;
    }
    for (const segment of v.segments) {
      if (typeof segment?.skill !== "string") {
        return undefined;
      }
      // 人工校对允许只写指令，重新打开时仍可编辑，说明保持为空。
      if (segment.description === undefined && segment.subtask?.trim()) {
        segment.description = "";
      }
      if (typeof segment.description !== "string") {
        return undefined;
      }
    }
    return v;
  } catch {
    return undefined;
  }
}

/** 仅为缺少主轨的示范提供人工建轨草稿，不把动作描述当作指令。 */
export function timelineEntry(sample: PreviewSample): WorkflowAnnotation {
  const existing = sample.annotations?.find(
    (entry) => entry.id === (sample.primary_action || "manual/actions"),
  );
  if (existing && !sample.timeline_cleared) {
    return existing;
  }
  return {
    id: "manual/actions",
    node: "人工标注",
    field: "actions",
    kind: "actions",
    text: JSON.stringify({
      task_description: sample.episode.tasks?.join("、") || "人工标注",
      segments: sample.episode.action_segments ?? [],
    }),
  };
}

/** 按主轨身份预览草稿。无效时间不得送入播放器。 */
export function reviewTimeline(
  sample: PreviewSample,
  changes?: Record<string, Correction>,
) {
  const original = sample.episode.action_segments;
  const primary = timelineEntry(sample);
  const change = changes?.[changeKey(sample.episode.episode_index, primary.id)];
  if (!change) {
    return original;
  }
  if (change.remove) {
    return [];
  }
  const result = actionValue(change.text ?? primary.text);
  const duration = sample.episode.length / sample.episode.fps;
  if (!result) {
    return original;
  }
  let end = 0;
  for (const segment of result.segments) {
    if (
      !Number.isFinite(segment.start) ||
      !Number.isFinite(segment.end) ||
      segment.start < end ||
      segment.end <= segment.start ||
      segment.end > duration
    ) {
      return original;
    }
    end = segment.end;
  }
  return result.segments;
}
