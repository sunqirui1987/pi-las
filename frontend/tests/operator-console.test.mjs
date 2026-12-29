/** 通过算子详情、在线测试和任务中心核对同一任务的生命周期，模型和 LAS 不参与。 */
import {
  h,
  mount,
  screen,
  fireEvent,
  click,
  fill,
  element,
  until,
  failure,
} from "./console.mjs";
import test from "node:test";
import assert from "node:assert/strict";
import Catalog from "../src/app/operators/page.tsx";
import { OperatorDetail } from "../src/features/operators/operator-detail.tsx";
import { TaskCenter } from "../src/features/task-center/task-center.tsx";

const id = "las_privacy_blur";
const task = "task_" + "b".repeat(32);
const input = { url: "https://example.org/clip.mov", categories: ["card"] };
const output = {
  result_json: "tos://sample/results/result.json",
  output_tos_path: "tos://sample/results/output.mp4",
};
const item = {
  operator_id: id,
  name: "隐私打码",
  description: "检查卡证区域",
  category: "视频",
  icon: "privacy",
  input_type: "object",
  input_hint: "单个视频",
  setup_hint: "先配置存储",
  external_data: "发送视频地址",
  example_input: input,
  example_output: output,
  result_view: "privacy",
  limits: [{ label: "时长", description: "最多 30 分钟" }],
  parameters: [
    {
      name: "url",
      type: "string",
      required: true,
      description: "原片下载地址",
    },
    { name: "categories", type: "array", description: "处理类别" },
  ],
  video_demo: {
    title: "样片对照",
    description: "比较卡证",
    before: input.url,
    after: "https://example.org/out.mp4",
  },
  test_examples: [
    {
      name: "卡证",
      show_video: true,
      example_input: input,
      example_output: output,
    },
    {
      name: "仅检测",
      example_input: { ...input, render: false },
      example_output: { ...output, output_tos_path: null },
    },
  ],
};
const path = "/operators/" + id;
const getDetail = "GET /internal" + path;
const submit = "POST /internal/operators/submit";
const poll = "POST /internal/operators/poll";
const accepted = {
  metadata: {
    task_id: task,
    task_status: "PENDING",
    submit_time: "2026-01-01T00:00:00Z",
  },
};
const completed = {
  metadata: {
    ...accepted.metadata,
    task_status: "COMPLETED",
    end_time: "2026-01-01T00:00:02Z",
  },
  data: output,
};

/** 分页游标透传、分类和检索同时生效，重置条件恢复全部卡片。 */
test("广场合并两页并筛选算子", async (t) => {
  mount(t, h(Catalog.default), {
    "GET /internal/operators": ({ query }) =>
      query.get("cursor") === "more"
        ? {
            items: [
              {
                ...item,
                name: "标注质检",
                operator_id: "quality",
                category: "质检",
                icon: "quality",
              },
            ],
          }
        : { items: [item], next_cursor: "more" },
  });
  await click(/视频 1/);
  fill('[placeholder="搜索名称、ID 或说明"]', "质检");
  await screen.findByText("没有匹配的算子");
  await click("清空条件");
  assert.equal(
    screen
      .getByRole("link", { name: "隐私打码 在线测试" })
      .getAttribute("href"),
    path + "?view=test",
  );
  assert.equal(document.querySelectorAll("article").length, 2);
});

/** API 表格与请求示例使用同一模板，样片同步只影响配对播放器。 */
test("示例参数展开、复制、切换 Poll 和样片同步", async (t) => {
  const { calls } = mount(
    t,
    h(OperatorDetail, { operatorID: id }),
    { [getDetail]: item },
    path,
  );
  await click("data 子字段");
  assert.equal(
    screen
      .getByRole("button", { name: "data 子字段" })
      .getAttribute("aria-expanded"),
    "true",
  );
  assert.ok(screen.getByText("原片下载地址"));
  await click("复制 Submit 请求 JSON");
  await screen.findByText(/复制失败/);
  const [before, after] = document.querySelectorAll(".operator-api video");
  before.currentTime = 3;
  fireEvent.seeked(before);
  assert.equal(after.currentTime, 3);
  before.playbackRate = 2;
  fireEvent.rateChange(before);
  assert.equal(after.playbackRate, 2);
  Object.defineProperty(before, "paused", { value: false });
  after.play = async () => {
    throw new Error("预览中断");
  };
  fireEvent.play(before);
  await screen.findByText(/同步播放失败/);
  fireEvent.error(before);
  await screen.findByText(/预览加载失败/);
  await click(/Poll 查询结果/);
  assert.match(element(".operator-api").textContent, /\/v1\/operators\/poll/);
  fill(".operator-api select", "1");
  assert.doesNotMatch(element(".operator-api").textContent, /处理后原片/);
  assert.equal(calls.length, 2);
});

/** 确认前不外发，未确认受理时复用原键，轮询异常只重试原任务。 */
test("外发确认、幂等重试、回执与下一次编辑", async (t) => {
  const { calls, handlers } = mount(
    t,
    h(OperatorDetail, { operatorID: id }),
    {
      [getDetail]: item,
      [submit]: () => failure(503, "服务暂不可用"),
      [poll]: () => failure(500, "查询中断"),
    },
    path + "?view=test",
  );
  await screen.findByLabelText("输入 JSON");
  fill("textarea", "{");
  await click("运行测试");
  assert.equal(element("textarea").getAttribute("aria-invalid"), "true");
  fill("textarea", JSON.stringify(input));
  fill(".operator-test select", "1");
  assert.equal(JSON.parse(element("textarea").value).render, false);
  fill(".operator-test select", "0");
  await click("运行测试");
  await click("取消");
  assert.equal(calls.length, 2);
  await click("运行测试");
  await click("确认并运行");
  await screen.findByText("服务暂不可用");
  handlers[submit] = accepted;
  await click("重试原提交");
  await screen.findByText("查询中断");
  const writes = calls.filter((c) => c.key === submit);
  assert.equal(writes.length, 2);
  assert.equal(writes[0].body.confirm_external, true);
  const keys = writes.map((c) => c.options.headers.get("Idempotency-Key"));
  assert.ok(keys[0]);
  assert.equal(keys[0], keys[1]);
  handlers[poll] = completed;
  await click("重试查询");
  await screen.findByText("运行成功");
  assert.equal(calls.at(-1).body.task_id, task);
  assert.equal(new URLSearchParams(location.search).get("task"), task);
  await click("新建任务");
  assert.equal(new URLSearchParams(location.search).has("task"), false);
  assert.deepEqual(JSON.parse(element("textarea").value), input);
});

/** 用户刷新后只恢复原回执，不自动补发未知结果。 */
test("未知结果保留上游核对提示", async (t) => {
  const { calls } = mount(
    t,
    h(OperatorDetail, { operatorID: id, initialTask: task }),
    {
      [getDetail]: item,
      [poll]: {
        metadata: {
          ...accepted.metadata,
          task_status: "FAILED",
          business_code: "MODEL_RESULT_UNKNOWN",
          error_msg: "结果未知",
        },
      },
    },
    path + "?task=" + task,
  );
  await screen.findByText("结果未确认");
  assert.equal(calls.filter((c) => c.key === submit).length, 0);
  await click("新建任务");
  assert.ok(element("textarea"));
});

/** 任务中心分页和详情分别访问原业务的读取接口。 */
test("任务中心切换算子和工作流回执", async (t) => {
  const summary = {
    id: task,
    kind: "console",
    resource_id: id,
    name: "隐私任务",
    status: "COMPLETED",
    submitted_at: accepted.metadata.submit_time,
  };
  mount(t, h(TaskCenter), {
    "GET /internal/tasks": ({ query }) =>
      query.get("cursor")
        ? {
            items: [
              {
                ...summary,
                id: "run1",
                resource_id: "flow",
                kind: "workflow",
                name: "校对管线",
              },
            ],
          }
        : { items: [summary], next_cursor: "next" },
    [poll]: completed,
    "GET /internal/workflows/flow/runs/run1": {
      id: "run1",
      status: "COMPLETED",
      version: 3,
      started_at: summary.submitted_at,
      result_dataset_id: "out",
      steps: [
        { position: 1, node_id: "step", status: "COMPLETED", episode: 0 },
      ],
    },
  });
  await click("任务中心");
  await click(/隐私任务/);
  await screen.findByText("查看输出和完整回执");
  assert.match(element("dialog pre").textContent, /output.mp4/);
  await click("返回任务列表");
  await click("下一页");
  await click(/校对管线/);
  await screen.findByText("工作流版本 v3");
  await click("返回任务列表");
  await click("上一页");
  await screen.findByText("隐私任务");
  await click("关闭弹窗");
  assert.equal(document.querySelector("dialog"), null);
});
