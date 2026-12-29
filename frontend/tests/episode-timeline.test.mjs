/** 用录制回放组件验证动作区间与帧刻度，无需下载视频。 */
import assert from "node:assert/strict";
import test from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { EpisodeTimeline } from "../src/features/datasets/episode-timeline.tsx";

/** 相邻动作后留有两秒空档，重复的自定义动作应共享一个图例。 */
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
  assert.match(html, /<p>夹起绿瓶<\/p>/);
  assert.doesNotMatch(html, /<p>接近瓶身<\/p>/);
  assert.match(html, /left:25%;width:12\.5%/);
  assert.match(html, /0:00\.00–0:02\.00 · 接近 · 接近瓶身/);
  assert.equal(html.match(/<\/span>Pick<\/li>/g)?.length, 1);
});

/** 空档仍保留其他可跳转的区间，空白录制则只展示播放器刻度。 */
test("区分片段结束、未覆盖时段与整条无标注", () => {
  for (const time of [3, 4, 6, 8]) {
    const html = timeline(time);
    assert.match(html, /当前位置没有动作标注/);
    assert.doesNotMatch(html, /aria-current/);
    assert.match(html, /查看全部 3 段动作/);
  }
  assert.match(timeline(5), /<p>夹起蓝瓶<\/p>/);
  const empty = timeline(0, []);
  assert.match(empty, /此 Episode 暂无动作标注/);
  assert.doesNotMatch(empty, /动作图例/);
});
