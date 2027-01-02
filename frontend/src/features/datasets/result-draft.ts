/** 仅从当前主轨读取时间轴，保留服务端保存的子任务。 */
import type {
  ActionSegment,
  PreviewSample,
  WorkflowAnnotation,
} from "../../adapters/datasets/datasets";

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
