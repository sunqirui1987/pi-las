/** 用固定工作流定义和本人回执验证画布编辑、版本保存、运行及失败恢复。 */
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
import { TaskCenter } from "../src/features/task-center/task-center.tsx";
import List from "../src/app/workflows/page.tsx";
import { WorkflowPageContent } from "../src/features/workflows/workflow-editor.tsx";

const id = "flow_" + "a".repeat(32);
const runID = "run_" + "b".repeat(32);
const flows = "/internal/workflows";
const flowPath = flows + "/" + id;
const runs = flowPath + "/runs";
const ref = { node_id: "video", version: 1 };
const node = {
  ...ref,
  name: "动作识别",
  ready: true,
  step_count: 1,
  spec: {
    steps: [
      {
        key: "run",
        operator_id: "caption",
        output: "labels",
      },
    ],
  },
  fields: [
    {
      output: "labels",
      operator_name: "动作",
      templates: [
        {
          id: "run",
          name: "视频",
          inputs: [
            { path: "/video", label: "机位", type: "video", source: "camera" },
            {
              path: "/model_name",
              label: "模型",
              type: "string",
              source: "default_model",
            },
            { path: "/query", label: "提示", type: "string" },
            {
              path: "/candidates",
              label: "候选",
              type: "array",
              item: "string",
              source: "episode",
              select: "/tasks",
            },
            {
              path: "/view",
              label: "视角",
              type: "string",
              enum: ["head_mounted", "fixed_camera"],
            },
          ],
          outputs: [{ path: "", type: "object", label: "结果" }],
        },
      ],
      action_segments: true,
    },
  ],
};
const graph = {
  nodes: [{ id: "action", ref, x: 420, y: 180 }],
  edges: [
    { from: "input", to: "action" },
    { from: "action", to: "output" },
  ],
};
const flow = {
  workflow_id: id,
  name: "清桌标注",
  creator: "甲",
  revision: 1,
  graph,
  preview: graph,
};
const step = {
  node_id: "action",
  node_name: "动作识别",
  position: 1,
  operator_id: "caption",
  episode: 0,
  status: "COMPLETED",
  window_start: 0,
  window_end: 6,
  output: { field: "labels", type: "text", text: '{"skill":"Pick"}' },
};
const run = {
  run_id: runID,
  mode: "all",
  input_dataset_id: "d",
  revision: 1,
  version: 1,
  status: "COMPLETED",
  started_at: "2026-01-02T10:00:00Z",
  ended_at: "2026-01-02T10:00:05Z",
  layout: {
    nodes: [{ id: "action", name: node.name, version: 1, x: 420, y: 180 }],
    edges: graph.edges,
    episodes: [0, 1],
  },
  steps: [
    step,
    {
      ...step,
      position: 2,
      episode: 1,
      reused: true,
      output: { ...step.output, text: "[]" },
    },
  ],
  result_dataset_id: "out",
};
const routes = {
  ["GET " + flows]: {
    items: [
      { ...flow, last_run_status: run.status, last_run_at: run.started_at },
    ],
  },
  ["GET " + flowPath]: flow,
  ["POST " + flowPath + "/preflight"]: {
    runnable: true,
    basis: "frozen",
    issues: [],
    episodes: 2,
    expanded_steps: 2,
    reused_steps: 0,
    max_submissions: 2,
  },
  ["GET " + runs]: { items: [run] },
  ["GET " + runs + "/" + runID]: run,
  "GET /internal/work-nodes": { items: [node] },
  "GET /internal/work-nodes/video": node,
  "GET /internal/datasets": {
    items: [
      { dataset_id: "d", name: "示教", source: "KODO", episodes: 2 },
      { dataset_id: "empty", name: "未绑定", source: "UNBOUND" },
    ],
  },
  "GET /internal/datasets/d/preview": {
    samples: [
      {
        episode: { episode_index: 0, cameras: [{ camera_key: "front" }] },
        annotations: [{ node: "物品", field: "objects", id: "annotation" }],
      },
    ],
  },
  ["PUT " + flowPath]: ({ body }) => ({
    ...flow,
    ...body,
    revision: body.revision + 1,
  }),
};

/** 按当前服务端修订挂载编辑器，不共享各用例的路由状态。 */
function editor(t, overrides = {}) {
  return mount(
    t,
    h(WorkflowPageContent, { id, run: "" }),
    { ...routes, ...overrides },
    "/workflows/" + id,
  );
}

/** 目录创建、筛选、打开历史及删除互不干扰。 */
test("工作流目录保留搜索和历史入口", async (t) => {
  const { calls } = mount(
    t,
    h(List.default),
    { ...routes, ["POST " + flows]: flow, ["DELETE " + flowPath]: undefined },
    "/workflows",
  );
  await screen.findByText(flow.name);
  fill('[placeholder="搜索工作流"]', "不存在");
  await click("清空搜索");
  await click("新建工作流");
  fill('[placeholder="输入工作流名称"]', "  新标注  ");
  await click("创建");
  await until(() => calls.some((c) => c.body?.name === "新标注"));
  await click(/清桌标注 的运行结果/);
  assert.equal(new URLSearchParams(location.search).get("history"), id);
  await click("清桌标注 的更多操作");
  await click("删除工作流");
  await click("确认删除");
  await until(() => calls.some((c) => c.key === "DELETE " + flowPath));
});

/** 深链可读取本人运行布局与逐条标注。 */
test("从运行详情定位结果数据集", async (t) => {
  mount(
    t,
    h(List.default),
    routes,
    "/workflows?history=" + id + "&run=" + runID,
  );
  await screen.findByText("已完成 2 / 2 步");
  assert.equal(
    screen.getByText("查看结果数据集").getAttribute("href"),
    "/datasets/out",
  );
  assert.match(element(".run-details").textContent, /caption/);
});

test("相同错误码按所选示范展示各自的失败原因", async (t) => {
  const code = "OPERATOR_OUTPUT_INVALID";
  const messages = ["物品实例编号重复。", "物品交互记录缺少可见证据。"];
  const failed = {
    ...run,
    status: "FAILED",
    result_dataset_id: undefined,
    code,
    steps: run.steps.map((item, index) => ({
      ...item,
      status: "FAILED",
      reused: false,
      output: undefined,
      code,
      message: messages[index],
    })),
  };
  mount(
    t,
    h(List.default),
    {
      ...routes,
      ["GET " + runs]: { items: [failed] },
      ["GET " + runs + "/" + runID]: failed,
    },
    "/workflows?history=" + id + "&run=" + runID,
  );
  await screen.findByText(messages[0]);
  assert.equal(screen.getAllByText(messages[0]).length, 1);
  assert.equal(screen.getByText(code).tagName, "CODE");
  fireEvent.change(element(".workflow-episode-choice select"), {
    target: { value: "1" },
  });
  await screen.findByText(messages[1], { exact: false });
});

/** 删除数据集不改变运行状态，详情仍解释结果链接缺失的原因。 */
test("结果数据集删除后列表保留成功记录，详情显示删除提示", async (t) => {
  const deleted = {
    ...run,
    result_dataset_id: undefined,
    result_dataset_deleted: true,
  };
  editor(t, {
    ["GET " + runs]: { items: [deleted] },
    ["GET " + runs + "/" + runID]: deleted,
  });
  await click("运行记录");
  const record = await screen.findByRole("button", { name: /运行全部.*成功$/ });
  assert.equal(record.querySelector(".run-outcome"), null);
  fireEvent.click(record);
  await screen.findByText("结果数据集已删除");
  assert.equal(screen.queryByText("查看结果数据集"), null);
});

/** 在无默认输入时，整链提交先打开输入端，过滤未绑定目录。 */
test("选择输入及并发度，重试未确认的整链提交", async (t) => {
  const post = "POST " + runs;
  const { handlers, calls } = editor(t, {
    ["GET " + runs]: { items: [] },
    [post]: () => failure(500, "运行未确认"),
  });
  await click("运行全部");
  await screen.findByRole("option", { name: "示教" });
  assert.equal(screen.queryByText("未绑定"), null);
  fill(".studio-dataset-form select", "d");
  fill(".studio-dataset-form label:nth-child(2) select", "3");
  await click("从此运行");
  await screen.findByText("运行未确认");
  handlers[post] = run;
  handlers["GET " + runs] = { items: [run] };
  await click("运行全部");
  await until(() => location.search.includes(runID));
  const submissions = calls.filter((c) => c.key === post);
  assert.equal(submissions.length, 2);
  assert.equal(
    submissions[0].options.headers.get("Idempotency-Key"),
    submissions[1].options.headers.get("Idempotency-Key"),
  );
  assert.deepEqual(submissions[1].body, {
    revision: 1,
    mode: "all",
    dataset_id: "d",
    parallelism: 3,
    basis: "frozen",
  });
  await click("运行记录");
  await click(/已生成结果数据集/);
  await screen.findByText("已完成 2 / 2 步");
});

/** 用端口菜单建立直连并拒绝重复边，添加节点可撤销，保存只提交当前图。 */
test("画布连线、添加、撤销与显式保存", async (t) => {
  const { calls } = editor(t, {
    ["GET " + flowPath]: { ...flow, graph: { nodes: [], edges: [] } },
    ["GET " + runs]: { items: [] },
  });
  await click("端口连线");
  await click("连接");
  await click("连接");
  await screen.findByText(/端口已有连线/);
  await click("断开");
  await click("关闭端口面板");
  await click("添加节点");
  assert.equal(screen.queryByText("通用节点"), null);
  await click("工作节点");
  fill('[aria-label="搜索工作节点"]', "无效");
  await screen.findByText("没有匹配的工作节点");
  fill('[aria-label="搜索工作节点"]', "动作");
  await click(/动作识别.*个步骤/);
  await click("撤销");
  await click("重做");
  await click("整理布局");
  fill('[aria-label="工作流名称"]', "新名称");
  await click("保存工作流");
  await until(() => calls.some((c) => c.body?.name === "新名称"));
  const saved = calls.find((c) => c.body?.name === "新名称").body;
  assert.equal(saved.graph.nodes.length, 1);
  assert.deepEqual(saved.graph.nodes[0].ref, ref);
  assert.equal(saved.graph.edges.length, 0);
});

/** 打开节点，检查前一版本的运行结果并提交新的机位与候选步骤。 */
test("节点面板编辑视频绑定并保留历史回执", async (t) => {
  const { calls } = editor(t);
  await screen.findByLabelText("运行概览");
  fireEvent.click(element('.react-flow__node[data-id="action"]'));
  await click("运行结果");
  await screen.findByText(/"skill"/);
  fill(".workflow-episode-choice select", "1");
  await screen.findByText("无匹配项");
  await click("节点配置");
  await screen.findByLabelText("模型来源");
  assert.equal(screen.queryByText("提取为节点"), null);
  assert.equal(screen.queryByText(/string · \/query/), null);
  await screen.findByText(/最多外发 2 次/);
  for (const name of ["模型", "提示", "视角", "候选"]) {
    fireEvent.change(screen.getByLabelText(name + "来源"), {
      target: { value: "0" },
    });
  }
  fireEvent.change(screen.getByLabelText("模型取值"), {
    target: { value: "demo" },
  });
  fireEvent.change(screen.getByLabelText("提示取值"), {
    target: { value: "固定输入" },
  });
  fireEvent.change(screen.getByLabelText("每行一项"), {
    target: { value: "拿起\n放下" },
  });
  const camera = await screen.findByText("front");
  fireEvent.change(camera.closest("select"), { target: { value: "front" } });
  fireEvent.change(screen.getByLabelText("视角取值"), {
    target: { value: "fixed_camera" },
  });
  await click("保存工作流");
  await until(() =>
    calls.some((c) =>
      c.body?.graph?.nodes[0]?.steps?.[0].bindings.some(
        (b) => b.value === "固定输入",
      ),
    ),
  );
  const saved = calls.filter((c) => c.key === "PUT " + flowPath).at(-1).body
    .graph.nodes[0];
  assert.equal(saved.parameters, undefined);
  const bindings = saved.steps[0].bindings;
  assert.deepEqual(bindings.find((b) => b.target === "/candidates").value, [
    "拿起",
    "放下",
  ]);
  assert.equal(bindings.find((b) => b.target === "/video").camera, "front");
  assert.equal(bindings.find((b) => b.target === "/model_name").value, "demo");
  await click("移除节点");
  await click("撤销");
  await until(() =>
    document.querySelector('.react-flow__node[data-id="action"]'),
  );
});

/** 保存冲突保留本地编辑并阻止带过期修订继续提交。 */
test("保存冲突阻止运行", async (t) => {
  const { calls } = editor(t, {
    ["PUT " + flowPath]: () => failure(409, "冲突"),
  });
  await screen.findByLabelText("运行概览");
  fill('[aria-label="工作流名称"]', "冲突草稿");
  await click("运行全部");
  await screen.findByText(/工作流已在其他页面更新/);
  assert.equal(element('[aria-label="工作流名称"]').value, "冲突草稿");
  assert.equal(
    calls.some((c) => c.key === "POST " + runs),
    false,
  );
});

/** 从保存的图读取预览位置，防止重新进入画布后只剩一条悬空连线。 */
test("重新打开工作流保留预览卡", async (t) => {
  editor(t, {
    ["GET " + flowPath]: {
      ...flow,
      graph: {
        ...graph,
        preview: { x: 30, y: 200 },
        edges: [...graph.edges, { from: "input", to: "preview" }],
      },
    },
  });
  await until(() =>
    document.querySelector('.react-flow__node[data-id="preview"]'),
  );
});

/** 从原有菜单打开预览，切换来源仅更新预览连线，不新建运行。 */
test("预览输入和已发布结果时不提交运行", async (t) => {
  const empty = { samples: [], empty: true, total: 0 };
  const { calls } = editor(t, {
    "GET /internal/datasets/d/preview": empty,
    "GET /internal/datasets/out/preview": empty,
  });
  await screen.findByLabelText("运行概览");
  await click("添加节点");
  await click("输入与输出");
  await click("数据集预览");
  await screen.findByText("没有可预览的录制。");
  assert.ok(calls.some((c) => c.key === "GET /internal/datasets/d/preview"));
  fireEvent.change(screen.getByLabelText("预览来源"), {
    target: { value: "output" },
  });
  await until(() =>
    calls.some((c) => c.key === "GET /internal/datasets/out/preview"),
  );
  await click("关闭弹窗");
  await click("保存工作流");
  await until(() => calls.some((c) => c.body?.graph?.preview));
  const saved = calls.filter((c) => c.body?.graph?.preview).at(-1).body.graph;
  assert.deepEqual(saved.edges, [
    ...graph.edges,
    { from: "output", to: "preview" },
  ]);
  assert.equal(saved.nodes.length, 1);
  assert.ok(!calls.some((c) => c.key === "POST " + runs));
});

/** 导入保留文件原文，自动建议副本名称，禁用无效项，提交时只选有效条目。 */
test("工作流导入按预览序号创建独立副本", async (t) => {
  const preview = "POST " + flows + "/import/preview";
  const submit = "POST " + flows + "/import";
  const { calls, handlers } = mount(
    t,
    h(List.default),
    {
      ...routes,
      [preview]: {
        items: [
          { number: 1, name: flow.name, inputs: 1, operators: 1 },
          {
            number: 2,
            name: "未连接",
            draft: "还没连线",
            inputs: 1,
            operators: 0,
          },
          {
            number: 3,
            name: "失效版本",
            problem: "节点不存在",
            inputs: 1,
            operators: 1,
          },
        ],
      },
      [submit]: () => failure(400, "请核对文件"),
    },
    "/workflows",
  );
  await screen.findByText(flow.name);
  const source = '{"value":9007199254740993}';
  fireEvent.change(element('input[type="file"]'), {
    target: { files: [new File([source], "工作流.json")] },
  });
  const input = await screen.findByLabelText("第 1 条工作流名称");
  assert.equal(input.value, flow.name + "（副本）");
  assert.ok(screen.getByLabelText("选择第 3 条工作流").disabled);
  fireEvent.click(screen.getByLabelText("选择第 2 条工作流"));
  fireEvent.change(input, { target: { value: "新标注" } });
  await click("创建 1 条工作流");
  await screen.findByText("请核对文件");
  assert.equal(input.value, "新标注");
  assert.deepEqual(calls.find((c) => c.key === submit).body, {
    files: [source],
    selection: [{ number: 1, name: "新标注" }],
  });
  handlers[submit] = { items: [{ workflow_id: "new", name: "新标注" }] };
  handlers["GET " + flows] = {
    items: [flow, { ...flow, workflow_id: "new", name: "新标注" }],
  };
  await click("创建 1 条工作流");
  await screen.findByText("新标注");
  assert.equal(element(".workflow-caption strong").textContent, flow.name);
});

/** 批量选择跨搜索保留，取消确认不下载，确认只保存服务端返回的原文。 */
test("工作流导出先核对明文参数再下载", async (t) => {
  const path = "POST " + flows + "/export";
  const data = {
    content: '{"value":9007199254740993}',
    names: ["甲", "乙"],
    values: [
      { workflow: "甲", node: "动作", target: "/query", value: "可核对的提示" },
    ],
  };
  const { calls } = mount(
    t,
    h(List.default),
    {
      ["GET " + flows]: {
        items: [
          { ...flow, name: "甲" },
          { ...flow, workflow_id: "other", name: "乙" },
        ],
      },
      [path]: data,
    },
    "/workflows",
  );
  const anchors = t.mock.method(
    window.HTMLAnchorElement.prototype,
    "click",
    () => {},
  );
  const blobs = t.mock.method(URL, "createObjectURL", () => "blob:local");
  await screen.findByText("甲");
  await click("导出");
  await click("选择乙");
  fill('[placeholder="搜索工作流"]', "甲");
  await click("选择甲");
  await click("导出 2 条");
  await screen.findByText("可核对的提示");
  assert.deepEqual(calls.find((c) => c.key === path).body.ids, ["other", id]);
  assert.equal(anchors.mock.callCount(), 0);
  await click("下载 JSON");
  assert.equal(anchors.mock.callCount(), 1);
  assert.equal(await blobs.mock.calls[0].arguments[0].text(), data.content);
  await click("甲 的更多操作");
  await click("导出工作流");
  await screen.findByText("可核对的提示");
  await click("取消");
  assert.equal(anchors.mock.callCount(), 1);
});

/** 明确回滚保留名称供重试，提交响应不明时只允许返回列表核对。 */
test("导入失败区分事务回滚和未确认的创建结果", async (t) => {
  const submit = "POST " + flows + "/import";
  const { calls, handlers } = mount(
    t,
    h(List.default),
    {
      ...routes,
      ["POST " + flows + "/import/preview"]: {
        items: [{ number: 1, name: "新画布", inputs: 1, operators: 0 }],
      },
      [submit]: () =>
        Response.json(
          { code: "IMPORT_ROLLED_BACK", message: "第 1 项写入失败" },
          { status: 500 },
        ),
    },
    "/workflows",
  );
  await screen.findByText(flow.name);
  const picker = element('input[type="file"]');
  fireEvent.change(picker, {
    target: { files: [new File([new Uint8Array([255])], "编码错误.json")] },
  });
  await screen.findByText(/请检查文件权限和 UTF-8 编码/);
  fireEvent.change(picker, {
    target: { files: [new File(["{}"], "流程.json")] },
  });
  await screen.findByLabelText("第 1 条工作流名称");
  await click("创建 1 条工作流");
  await screen.findByText("第 1 项写入失败");
  assert.equal(screen.getByLabelText("第 1 条工作流名称").value, "新画布");
  handlers[submit] = () => failure(502, "网络中断");
  await click("创建 1 条工作流");
  await screen.findByText(/未能确认创建结果/);
  assert.equal(screen.queryByRole("button", { name: "创建 1 条工作流" }), null);
  await click("返回列表");
  assert.equal(calls.filter((c) => c.key === submit).length, 2);
});

/** 等待转换的目录不能作为工作流输入。 */
test("工作流预览只接受已就绪的数据集", async (t) => {
  const { isReadableDataset } =
    await import("../src/adapters/datasets/datasets.ts");
  const raw = { source: "KODO", preview_kind: "containers", format: "MCAP" };
  assert.equal(isReadableDataset(raw), false);
  assert.equal(
    isReadableDataset({
      ...raw,
      preview_kind: "episodes",
      format: "LEROBOT_V3",
      conversion: { state: "READY" },
    }),
    true,
  );
});

/** 服务端只返回就绪页，空页仍能在转换完成后自动出现输入。 */
test("工作流等待录制转换就绪后自动刷新", async (t) => {
  let reads = 0;
  editor(t, {
    ["GET " + runs]: { items: [] },
    "GET /internal/datasets": ({ query }) => {
      assert.equal(query.get("kind"), "ready");
      reads++;
      if (reads === 1) {
        return { items: [], pending: true };
      }
      return routes["GET /internal/datasets"];
    },
  });
  await click("运行全部");
  await screen.findByText(/有录制正在转换/);
  await screen.findByRole("option", { name: "示教" }, { timeout: 6000 });
  assert.equal(screen.queryByText(/有录制正在转换/), null);
  assert.equal(reads, 2);
});

/** 同一会话清空和撤销后，已打开的历史及卡片均应重新读取，无需用户手动刷新。 */
test("清空任务中心联动工作流历史和最近状态，撤销可恢复", async (t) => {
  const batch = { batch: "hide_" + "c".repeat(32), count: 1 };
  const task = {
    id: runID,
    kind: "workflow",
    resource_id: id,
    name: flow.name,
    status: "COMPLETED",
    submitted_at: run.started_at,
  };
  let hidden = false;
  mount(
    t,
    h("div", null, h(List.default), h(TaskCenter)),
    {
      ...routes,
      ["GET " + flows]: () =>
        hidden ? { items: [flow] } : routes["GET " + flows],
      ["GET " + runs]: () => ({ items: hidden ? [] : [run] }),
      "GET /internal/tasks": () => ({
        items: hidden ? [] : [task],
        counts: { active: 0, completed: hidden ? 0 : 1, failed: 0 },
      }),
      "POST /internal/tasks/hide": () => {
        hidden = true;
        return batch;
      },
      "POST /internal/tasks/restore": () => {
        hidden = false;
        return batch;
      },
    },
    "/workflows?history=" + id,
  );
  await screen.findByRole("group", { name: "我的运行" });
  await click("任务中心");
  await click("清空已结束");
  await click("确认清空");
  await screen.findByText("还没有运行记录");
  await screen.findByLabelText("清桌标注 的运行结果，未运行");
  await click("撤销");
  await screen.findByRole("group", { name: "我的运行" });
  await screen.findByLabelText("清桌标注 的运行结果，成功");
});
