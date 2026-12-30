/** 以服务端渲染核对报告选择，使用本地示例，不提交任务。 */
import assert from "node:assert/strict";
import test from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { OperatorReport } from "../src/features/operators/operator-report.tsx";

/** 相同数据按展示契约选择报告，未指定视图不进行业务推断。 */
test("按声明选择报告并保留通用输出路径", () => {
  const data = {
    preset_checks: [{ type: "video_basic_v2", summary: { total_count: 1 } }],
    result: { verdict: "REVIEW", summary: "画面证据不足" },
  };
  /** 组件只接收展示类型与业务输出，无需传入算子编号。 */
  function report(view) {
    return renderToStaticMarkup(createElement(OperatorReport, { view, data }));
  }
  assert.match(report("precheck"), /video_basic_v2/);
  assert.match(report("annotation_quality"), /画面证据不足/);
  assert.equal(report(undefined), "");
});
