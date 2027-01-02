/** 验证时间轴即时校对、删除和跨条隔离，不访问控制台。 */
import test from "node:test";
import assert from "node:assert/strict";
import {
  actionValue,
  changeKey,
  reviewTimeline,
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

test("同字段跨 Episode 的草稿互相隔离，删除主轨后不提升旁路标注", () => {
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
  const changes = { [changeKey(4, "second")]: { text: action(4) } };
  assert.equal(reviewTimeline(sample, changes)[0].end, 2);
  changes[changeKey(3, "second")] = { text: action(6) };
  assert.equal(reviewTimeline(sample, changes)[0].end, 6);
  changes[changeKey(3, "second")] = { text: action(null) };
  assert.equal(reviewTimeline(sample, changes)[0].end, 2);
  changes[changeKey(3, "second")] = { remove: true };
  assert.deepEqual(reviewTimeline(sample, changes), []);
  changes[changeKey(3, "first")] = { remove: true };
  assert.deepEqual(reviewTimeline(sample, changes), []);
  assert.equal(sample.episode.action_segments[0].end, 2);
});
