/** 验证时间轴指令与主轨选择，不访问控制台。 */
import test from "node:test";
import assert from "node:assert/strict";
import {
  actionValue,
  timelineEntry,
} from "../src/features/datasets/result-draft.ts";

/** 服务端允许只填写子任务，刷新后该主轨仍应允许再次编辑。 */
test("只含子任务的校对保留指令和空说明", () => {
  const segment = { start: 0, end: 1, skill: "Pick", subtask: "拿起杯子" };
  const text = JSON.stringify({
    task_description: "取杯",
    segments: [segment],
  });
  assert.deepEqual(actionValue(text).segments, [
    { ...segment, description: "" },
  ]);
});

/** 构造带唯一动作区间的标注。 */
function action(end) {
  return JSON.stringify({
    task_description: "取杯",
    segments: [{ start: 0, end, skill: "Pick", description: "拿起杯子" }],
  });
}

test("时间轴使用已指定主轨，清空后不提升旁路标注", () => {
  const sample = {
    episode: {
      episode_index: 3,
      length: 80,
      fps: 10,
      action_segments: JSON.parse(action(2)).segments,
    },
    primary_action: "second",
    annotations: [
      { id: "first", text: action(1) },
      { id: "second", text: action(2), kind: "actions" },
    ],
  };
  assert.equal(timelineEntry(sample).id, "second");
  assert.equal(
    timelineEntry({ ...sample, timeline_cleared: true }).id,
    "manual/actions",
  );
  assert.equal(
    timelineEntry({ ...sample, primary_action: undefined }).id,
    "manual/actions",
  );
});
