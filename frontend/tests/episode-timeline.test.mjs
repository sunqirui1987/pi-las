/** 用录制回放组件验证动作区间与帧刻度，无需下载视频。 */
import assert from "node:assert/strict";
import test from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { EpisodeTimeline } from "../src/features/datasets/episode-timeline.tsx";

/** 相邻动作后留有两秒空档，重复的自定义动作应共享颜色。 */
const actions = [
  { start: 0, end: 2, skill: "approach", description: "接近瓶身" },
  { start: 2, end: 3, skill: "Pick", description: "夹起绿瓶" },
  { start: 5, end: 6, skill: "Pick", description: "夹起蓝瓶" },
];

/** 在指定的 Episode 相对时刻读取用户与辅助技术看到的时间轴。 */
function timeline(time, segments = actions) {
  return renderToStaticMarkup(
    createElement(EpisodeTimeline, {
      time,
      segments,
      duration: 8,
      fps: 25,
      onSeek: assert.fail,
    }),
  );
}

/** 边界落在下一段，避免两段同时被选中。 */
test("相邻动作在交界处切换，保留帧步长与真实区间", () => {
  const html = timeline(2);
  assert.match(html, /aria-valuetext="0:02\.00"/);
  assert.match(html, /step="0\.04"/);
  assert.match(html, /<strong>Pick · <\/strong>使用总任务/);
  assert.match(
    html,
    /aria-label="0:02.00–0:03.00 · Pick · 夹起绿瓶" aria-current="true"/,
  );
  assert.match(html, /left:25%;width:12\.5%/);
  assert.match(html, /0:00\.00–0:02\.00 · approach · 接近瓶身/);
  assert.doesNotMatch(html, /动作图例/);
});

/** 空档仍保留其他可跳转的区间，空白录制则只展示播放器刻度。 */
test("区分片段结束、未覆盖时段与整条无标注", () => {
  for (const time of [3, 4, 6, 8]) {
    const html = timeline(time);
    assert.match(html, /class="action-now">使用总任务/);
    assert.doesNotMatch(html, /aria-current/);
    assert.match(html, /动作时间轴<span>3 段/);
  }
  assert.match(timeline(5), /夹起蓝瓶" aria-current="true"/);
  const empty = timeline(0, []);
  assert.match(empty, /暂无动作片段/);
  assert.doesNotMatch(empty, /动作图例/);
});

/** 原始动作和训练指令分别统计，不能把动作名或描述当成子任务。 */
test("只有动作时说明如何补充子任务，含指令时展示该段的指令", () => {
  const html = renderToStaticMarkup(
    createElement(EpisodeTimeline, {
      segments: actions,
      source: "沿用原始录制的时间轴",
      duration: 8,
      fps: 25,
      time: 2,
      onEdit: assert.fail,
      onSeek: assert.fail,
    }),
  );
  assert.match(html, /动作时间轴<span>3 段/);
  assert.doesNotMatch(html, /0 段有子任务/);
  assert.match(html, /使用总任务/);
  assert.match(html, /动作时序标注/);
  const withTask = timeline(1, [{ ...actions[0], subtask: "移到瓶口上方" }]);
  assert.match(withTask, /1 段 · 1 段有子任务/);
  assert.match(withTask, /子任务指令 · 移到瓶口上方/);
});

/** 持续语言只在下一条指令生效时切换，观察片段的终点不会清空它。 */
test("跨过动作空档仍沿用上一条子任务", () => {
  const segments = [
    { ...actions[0], subtask: "拿起瓶子" },
    { ...actions[2], subtask: "放下瓶子" },
  ];
  const gap = timeline(4, segments);
  assert.doesNotMatch(
    gap,
    /class="dataset-action-segment"[^>]*aria-current="true"/,
  );
  assert.match(gap, /aria-current="true" aria-label="第 1–125 帧 · 拿起瓶子"/);
  assert.match(gap, /动作结束后延续/);
  assert.match(gap, /子任务指令 · 拿起瓶子/);
  assert.match(timeline(5, segments), /子任务指令 · 放下瓶子/);
});

test("提前生效、无指令的观察段和尾帧共用连续指令轨", () => {
  const segments = [
    { ...actions[1], subtask: "夹起绿瓶", subtask_start: 0 },
    { ...actions[2] },
    {
      start: 7,
      end: 8,
      skill: "放置",
      description: "松开夹爪",
      subtask: "放下绿瓶",
      subtask_start: 6.5,
    },
  ];
  const head = timeline(0, segments);
  assert.match(head, /覆盖 100% · 200\/200 帧/);
  assert.match(head, /提前生效 · 第 1–163 帧/);
  assert.match(head, /1 段动作未写指令/);
  assert.match(timeline(5, segments), /动作结束后延续 · 第 1–163 帧/);
  assert.match(
    timeline(6.52, segments),
    /aria-current="true" aria-label="第 164–200 帧 · 放下绿瓶"/,
  );
  assert.match(timeline(8, segments), /子任务指令 · 放下绿瓶/);
});
