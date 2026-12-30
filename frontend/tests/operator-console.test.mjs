/** 通过算子详情、在线测试和任务中心核对同一任务的生命周期，模型和 LAS 不参与。 */
import {
  h,
  member,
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

const id = "las_embodied_precheck";
const task = "task_" + "b".repeat(32);
const input = {
  inputs: [{ type: "input_video", video_uri: "https://example.org/clip.mov" }],
  preset_checks: [{ type: "video_basic_v2" }],
};
const output = {
  preset_checks: [
    { type: "video_basic_v2", summary: { total_count: 1, passed_count: 1 } },
  ],
};
const item = {
  operator_id: id,
  name: "具身数据预检",
  description: "检查视频画质",
  category: "视频",
  icon: "precheck",
  input_type: "object",
  input_hint: "单个视频",
  setup_hint: "先配置火山数据湖",
  external_data: "发送视频地址",
  example_input: input,
  example_output: output,
  result_view: "precheck",
  limits: [{ label: "时长", description: "最多 30 分钟" }],
  parameters: [
    {
      name: "inputs",
      type: "object[]",
      required: true,
      description: "原片下载地址",
    },
    { name: "preset_checks", type: "object[]", description: "内置检查" },
  ],
  video_demo: {
    title: "预检样片",
    description: "查看画质",
    before: input.inputs[0].video_uri,
  },
  test_examples: [
    {
      name: "基础画质",
      show_video: true,
      example_input: input,
      example_output: output,
    },
    {
      name: "检查花屏",
      example_input: {
        ...input,
        preset_checks: [{ type: "video_corruption" }],
      },
      example_output: { preset_checks: [{ type: "video_corruption" }] },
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
      .getByRole("link", { name: "具身数据预检 在线测试" })
      .getAttribute("href"),
    path + "?view=test",
  );
  assert.equal(document.querySelectorAll("article").length, 2);
});

/** API 表格与请求示例使用同一模板，预览失败后仍能访问原片。 */
test("示例参数展开、复制、切换 Poll 和预览失败", async (t) => {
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
  const before = element(".operator-api video");
  assert.equal(
    screen.getByRole("link", { name: "输入视频原片" }).getAttribute("href"),
    input.inputs[0].video_uri,
  );
  fireEvent.error(before);
  await screen.findByText(/预览加载失败/);
  await click(/Poll 查询结果/);
  assert.match(element(".operator-api").textContent, /\/v1\/operators\/poll/);
  fill(".operator-api select", "1");
  assert.equal(document.querySelector(".operator-api video"), null);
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
  assert.equal(
    JSON.parse(element("textarea").value).preset_checks[0].type,
    "video_corruption",
  );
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
    name: "预检任务",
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
  await click(/^预检任务/);
  await screen.findByText("查看输出和完整回执");
  assert.match(element("dialog pre").textContent, /video_basic_v2/);
  await click("返回任务列表");
  await click("下一页");
  await click(/^校对管线/);
  await screen.findByText("工作流版本 v3");
  await click("返回任务列表");
  await click("上一页");
  await screen.findByText("预检任务");
  await click("关闭弹窗");
  assert.equal(document.querySelector("dialog"), null);
});

/** 广场按缺失类型分别引导，不会为了读取连接状态调用配置接口。 */
test("管理员可分别配置两类连接，重新检查后仅解锁已配置的卡片", async (t) => {
  const list = "GET /internal/operators";
  const model = {
    ...item,
    operator_id: "quality",
    name: "具身标注质检",
    missing_connection: "model",
  };
  const { handlers } = mount(t, h(Catalog.default), {
    [list]: { items: [model, { ...item, missing_connection: "las" }] },
  });
  const setup = await screen.findByRole("link", { name: "配置大模型" });
  assert.equal(setup.getAttribute("href"), "/admin/model-connection");
  assert.equal(
    screen.getByRole("link", { name: "配置火山数据湖" }).getAttribute("href"),
    "/admin/las-connection",
  );
  assert.equal(document.querySelectorAll("article button:disabled").length, 2);
  assert.ok(screen.getByRole("link", { name: item.name + " API 接入" }));
  handlers[list] = { items: [model, item] };
  await click("重新检查连接");
  await screen.findByRole("link", { name: item.name + " 在线测试" });
  assert.equal(document.querySelectorAll("article button:disabled").length, 1);
  assert.equal(screen.queryByRole("link", { name: "配置火山数据湖" }), null);
});

/** 成员从直接链接进入仍可查文档，不能通过提交表单或确认弹窗绕过缺配提示。 */
test("成员缺少连接时只读且不显示管理链接", async (t) => {
  const { calls } = mount(
    t,
    h(OperatorDetail, { operatorID: id }),
    {
      "GET /internal/auth/me": member,
      [getDetail]: { ...item, missing_connection: "las" },
    },
    path + "?view=test",
  );
  await screen.findByText(/请联系平台管理员配置火山数据湖/);
  assert.equal(document.querySelector('a[href^="/admin"]'), null);
  assert.equal(screen.getByRole("button", { name: "运行测试" }).disabled, true);
  fireEvent.submit(element(".operator-task-form"));
  assert.equal(document.querySelector("dialog"), null);
  assert.ok(screen.getByRole("link", { name: /API 接入/ }));
  assert.equal(calls.length, 2);
});

/** 使用已有连接但不预设模型，模板切换和精确大整数均保留。 */
test("模型 ID 与质检 JSON 双向编辑，提交采用用户选择的模型", async (t) => {
  const quality = "embodied_annotation_quality_check";
  const input = {
    model_name: "YOUR_VIDEO_MODEL_ID",
    template_name: "batch_report",
    inputs: {},
  };
  const example = { ...input, template_name: "hand_pose" };
  const { calls } = mount(
    t,
    h(OperatorDetail, { operatorID: quality }),
    {
      ["GET /internal/operators/" + quality]: {
        operator_id: quality,
        name: "具身标注质检",
        input_type: "object",
        example_model_field: "model_name",
        parameters: [
          {
            name: "model_name",
            type: "string",
            required: true,
            description: "模型 ID",
          },
        ],
        external_data: "发送统计摘要",
        example_input: input,
        example_output: {},
        test_examples: [
          { name: "批次报告", example_input: input, example_output: {} },
          { name: "手部轨迹", example_input: example, example_output: {} },
        ],
      },
      [submit]: () => failure(400, "模拟拒绝"),
    },
    "/operators/" + quality + "?view=test",
  );
  const field = await screen.findByRole("textbox", { name: /模型 ID/ });
  assert.equal(field.value, "");
  await click("运行测试");
  await screen.findByText("请填写模型 ID 后再运行。");
  fill(
    "textarea",
    '{"model_name":"from-json","template_name":"batch_report","inputs":{"n":9007199254740993}}',
  );
  assert.equal(field.value, "from-json");
  fireEvent.change(field, { target: { value: "selected-model" } });
  assert.match(element("textarea").value, /9007199254740993/);
  fill(".operator-test select", "1");
  assert.equal(
    JSON.parse(element("textarea").value).model_name,
    "selected-model",
  );
  await click("运行测试");
  await click("确认并运行");
  await screen.findByText("模拟拒绝");
  assert.equal(
    calls.find((request) => request.key === submit).body.data.model_name,
    "selected-model",
  );
});

/** 搜索与清空共用跨页条件，确认重试复用幂等键，活动任务没有删除入口。 */
test("任务中心按状态搜索、删除、批量清空和撤销", async (t) => {
  const hide = "POST /internal/tasks/hide";
  const restore = "POST /internal/tasks/restore";
  const list = "GET /internal/tasks";
  const batch = { batch: "hide_" + "a".repeat(32), count: 21 };
  const summary = {
    id: task,
    kind: "console",
    resource_id: id,
    name: "演示预检",
    submitted_at: accepted.metadata.submit_time,
  };
  const { calls, handlers } = mount(t, h(TaskCenter), {
    [list]: ({ query }) => {
      const active = query.get("group") === "active";
      return {
        items: [{ ...summary, status: active ? "PENDING" : "TIMEOUT" }],
        counts: { active: 1, completed: 2, failed: 21 },
      };
    },
    [hide]: () => failure(500, "更新未确认"),
    [restore]: batch,
  });
  await click("任务中心");
  await click("展开任务中心");
  await click(/^运行中/);
  await screen.findByText("排队中");
  assert.equal(document.querySelector(".task-delete"), null);
  assert.equal(document.querySelector(".task-clear"), null);
  await click(/^失败/);
  fill('[aria-label="搜索任务名称"]', "预检");
  await click("清空失败");
  await screen.findByText("清空 21 条任务记录？");
  await click("取消");
  assert.ok(!calls.some((c) => c.key === hide));
  await click("清空失败");
  await click("确认清空");
  await screen.findByText("更新未确认");
  handlers[hide] = batch;
  await click("确认清空");
  await click("撤销");
  await until(() => calls.some((c) => c.key === restore));
  const writes = calls.filter((c) => c.key === hide);
  assert.deepEqual(writes[0].body, {
    group: "failed",
    query: "预检",
    count: 21,
  });
  assert.equal(
    writes[0].options.headers.get("Idempotency-Key"),
    writes[1].options.headers.get("Idempotency-Key"),
  );
  assert.deepEqual(calls.find((c) => c.key === restore).body, batch);
  handlers[hide] = { ...batch, count: 1 };
  await click("删除记录 演示预检");
  await click("确认删除");
  await screen.findByText("已移除 1 条记录");
  assert.deepEqual(calls.filter((c) => c.key === hide).at(-1).body, {
    id: task,
    count: 1,
  });
  await click("收起任务中心");
});
