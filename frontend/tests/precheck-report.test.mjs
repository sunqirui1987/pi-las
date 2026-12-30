/** 对照内置检查的参考报告，确保检查数量和时间区间来自业务数据。 */
import test from "node:test";
import assert from "node:assert/strict";
import { precheckGroups } from "../src/features/operators/precheck-report.ts";

/** 不按条目数重算汇总，不拼接相邻区间或误报未检查的项目。 */
test("预检分组保留汇总、视角与独立异常区间", () => {
  const groups = precheckGroups({
    preset_checks: [
      {
        type: "video_basic_v2",
        summary: { total_count: 1, passed_count: 0, flagged_count: 1 },
        items: [
          {
            name: "blackScreen",
            view_id: "video1",
            status: "flagged",
            interval_seconds: [[0, 10]],
          },
        ],
      },

      {
        type: "video_corruption",
        summary: { total_count: 3, review_count: 1 },
        items: [
          {
            name: "videoCorruption",
            status: "review",
            interval_seconds: [
              [0, 2],
              [4, 8],
              [9, 3],
            ],
          },
        ],
      },
    ],
  });
  assert.deepEqual(groups[0].counts, ["检查 1", "通过 0", "告警 1"]);
  assert.deepEqual(groups[0].alerts, ["video1 · 黑屏 · flagged · 0–10 秒"]);
  assert.deepEqual(groups[1].alerts, [
    "videoCorruption · review · 0–2 秒 · 4–8 秒",
  ]);
  assert.deepEqual(groups[1].counts, ["检查 3", "待复核 1"]);
  assert.deepEqual(precheckGroups({ preset_checks: [null, {}] }), []);
});
