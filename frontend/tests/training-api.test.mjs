/** 在模拟的同源传输层验证跨页多选、预检、重试与下载路径。 */
import test from "node:test";
import assert from "node:assert/strict";
import {
  h,
  mount,
  screen,
  click,
  fireEvent,
  element,
  failure,
  member,
  until,
} from "./console.mjs";
import { TrainingGuide } from "../src/features/training-api/training-guide.tsx";
import { loginDestination } from "../src/features/accounts/console-routes.ts";

const source = {
  dataset_id: "cube",
  alias: "set-01",
  display_name: "方块入盒",
  revision: "sample",
  lengths: [120, 120],
  train: [0],
  validation: [1],
  bytes: 100,
  profile: {
    robot: "so_follower",
    fps: 30,
    cameras: ["front"],
    action: ["gripper"],
    state: ["gripper"],
  },
};
const plan = {
  revision: "fixed",
  template: "pi07",
  name: "测试训练数据",
  version: 2,
  quality: {
    total: 4,
    frames: 160,
    subtask_frames: 80,
    review_required: 1,
    camera: 4,
    state: 4,
    action: 4,
    removed: 0,
    score: 60,
    confidence: null,
    assessed: 0,
  },
  horizon: 16,
  sources: [source, { ...source, dataset_id: "pen", alias: "set-02" }],
  issues: [],
};

/** 预检只使用就绪数据，修改参数清除旧确认，网络中断不重复提交。 */
test("发布训练跨页选择并按原键重试", async (t) => {
  const keys = [];
  const { calls, navigation } = mount(
    t,
    h(TrainingGuide),
    {
      "GET /internal/auth/me": member,
      "GET /internal/datasets": ({ query }) =>
        query.has("after")
          ? { items: [{ dataset_id: "pen", name: "放笔入杯", episodes: 2 }] }
          : {
              items: [{ dataset_id: "cube", name: "方块入盒", episodes: 2 }],
              next: "cube",
            },
      "GET /internal/training/plans": [],
      "POST /internal/training/preview": plan,
      "POST /internal/training/plans": ({ options }) => {
        keys.push(options.headers.get("Idempotency-Key"));
        return keys.length === 1
          ? failure(502, "响应中断")
          : { ...plan, plan_id: "training-01" };
      },
    },
    "/training-api",
  );
  fireEvent.click(await screen.findByRole("checkbox", { name: "方块入盒" }));
  await click("下一页");
  fireEvent.click(await screen.findByRole("checkbox", { name: "放笔入杯" }));
  await click("下一步");
  assert.equal(screen.queryByText(/训练字段映射|输出机型/), null);
  const examples = screen.getByText(/附带训练器示例/);
  assert.equal(examples.closest("details").open, false);
  fireEvent.click(examples);
  fireEvent.click(screen.getByRole("radio", { name: /π0.7/ }));
  await click("预检所选数据");
  await screen.findByText("核对训练数据");
  assert.equal(screen.queryByRole("checkbox"), null);
  await click("返回配置");
  fireEvent.click(screen.getByText("划分与动作窗口"));
  fireEvent.change(screen.getByRole("spinbutton"), { target: { value: "8" } });
  assert.equal(screen.queryByRole("button", { name: "固化并发布" }), null);
  await click("预检所选数据");

  await click("固化并发布");
  await screen.findByText("响应中断");
  await click("固化并发布");
  await until(() => navigation.includes("/training-api?release=training-01"));
  assert.ok(keys[0]);
  assert.equal(keys[0], keys[1]);
  const submit = calls.find((c) => c.key === "POST /internal/training/plans");
  assert.deepEqual(submit.body.dataset_ids, ["cube", "pen"]);
  assert.equal(submit.body.revision, "fixed");
  assert.equal(submit.body.horizon, 8);

  assert.equal(submit.body.template, "pi07");
  assert.equal(submit.body.merge, false);
  assert.equal("confirmed" in submit.body, false);

  assert.equal(
    loginDestination(
      "user",
      "https://console.test/login?next=/training-api%3Fdataset%3Dcube",
    ),
    "/training-api?dataset=cube",
  );
});

/** 模板缺少特征时必须保留原因并禁止发布。 */
test("训练预检阻断与数据集详情带入", async (t) => {
  mount(
    t,
    h(TrainingGuide, { initial: "cube" }),
    {
      "GET /internal/datasets": { items: [] },
      "GET /internal/datasets/cube": { dataset_id: "cube", name: "缺少动作" },
      "GET /internal/training/plans": [],
      "POST /internal/training/preview": {
        ...plan,
        issues: ["需要补采真实动作"],
      },
    },
    "/training-api",
  );
  await click("下一步");
  await click("预检所选数据");
  await screen.findByText("需要补采真实动作");
  assert.equal(screen.queryByRole("button", { name: "固化并发布" }), null);
  await click("返回配置");
  fireEvent.click(screen.getByText("已选 1 个数据集"));
  await click("移除 缺少动作");
  assert.equal(screen.queryByText("需要补采真实动作"), null);
});

/** 弹窗取消不改选择。部分重复和完全重复都保留来源，明确同意后才按示范合并。 */
for (const shared of [1, 2]) {
  test(`发布训练处理 ${shared} 条重复示范`, async (t) => {
    const items = [
      { dataset_id: "cube", name: "原始录制" },
      { dataset_id: "pen", name: "校对版本" },
      { dataset_id: "other", name: "其他任务" },
    ];
    const sources = items.map((item, i) => ({
      ...source,
      ...item,
      display_name: item.name,
      alias: "set-0" + (i + 1),
      is_result: i === 1,
    }));
    const { calls, navigation } = mount(
      t,
      h(TrainingGuide),
      {
        "GET /internal/datasets": { items },
        "GET /internal/training/plans": [],
        "POST /internal/training/preview": ({ body }) =>
          body.dataset_ids.length === 3
            ? {
                ...plan,
                sources,
                quality: {
                  ...plan.quality,
                  removed: shared,
                  total: 6 - shared,
                },
                overlaps: [{ aliases: ["set-01", "set-02"], count: shared }],
              }
            : plan,
        "POST /internal/training/plans": { ...plan, plan_id: "merged" },
      },
      "/training-api",
    );
    for (const item of items) {
      fireEvent.click(await screen.findByRole("checkbox", { name: item.name }));
    }
    await click("下一步");
    await click("预检所选数据");
    await screen.findByRole("dialog");
    await click("返回修改");
    await click("预检所选数据");
    const review = await screen.findByRole("dialog");
    assert.match(review.textContent, /去除副本/);
    assert.match(
      review.textContent,
      new RegExp("合并后" + (6 - shared) + " 条"),
    );
    await click("去重并合并");
    await screen.findByText("核对训练数据");
    const checks = calls.filter(
      (c) => c.key === "POST /internal/training/preview",
    );
    assert.deepEqual(checks[0].body, checks[1].body);
    assert.ok(!calls.some((c) => c.key === "POST /internal/training/plans"));
    await click("固化并发布");
    await until(() => navigation.includes("/training-api?release=merged"));
    const submit = calls.find((c) => c.key === "POST /internal/training/plans");
    assert.equal(submit.body.merge, true);
    assert.deepEqual(submit.body.dataset_ids, ["cube", "pen", "other"]);
  });
}

/** 新旧版本共用列表，调用直接进入详情，删除需要确认并刷新。 */
test("发布记录按版本搜索并删除", async (t) => {
  let records = [
    { ...plan, plan_id: "released", created_at: "2026-01-01T00:00:00Z" },
  ];
  const { navigation } = mount(
    t,
    h(TrainingGuide),
    {
      "GET /internal/datasets": { items: [] },
      "GET /internal/training/plans": () => records,
      "DELETE /internal/training/plans/released": () => {
        records = [];
        return true;
      },
    },
    "/training-api?view=history",
  );
  await screen.findByText(plan.name);
  assert.equal(screen.queryByText(/重新预检/), null);
  fireEvent.change(screen.getByRole("searchbox"), {
    target: { value: "不存在" },
  });
  await click("清空搜索");
  await click("调用数据集");
  assert.ok(navigation.includes("/training-api?release=released"));
  await click("删除发布记录");
  await click("取消");
  assert.equal(records.length, 1);
  await click("删除发布记录");
  await click("确认删除");
  await screen.findByText("还没有发布记录");
  assert.equal(records.length, 0);
});

/** 独立接入页按编号读取固定版本，不依赖最近发布列表。关联只发送 Key 编号。 */
test("π0.7 版本可复制样本和组批代码，使用工作台 API Key", async (t) => {
  const release = { ...plan, plan_id: "released" };
  const secret = "pi_client_" + "x".repeat(32);
  const { calls } = mount(
    t,
    h(TrainingGuide),
    {
      "GET /internal/datasets": { items: [] },
      "GET /internal/training/plans/released": release,
      "GET /internal/tokens": [{ id: "client", name: "训练机" }],
      "POST /internal/training/plans/released/key": ({ body }) => {
        release.api_key_id = body.api_key_id;
        return true;
      },
      "POST /internal/tokens/client/display": [
        { id: "client", name: "训练机", state: "visible", secret },
      ],
    },
    "/training-api?release=released",
  );
  await screen.findByText("训练数据已发布");
  assert.match(element("pre").textContent, /pi07_input/);
  assert.match(element("pre").textContent, /"released"/);
  await click("安装 SDK");
  assert.ok(element('a[href$=".whl"]'));
  assert.match(
    element("dialog").textContent,
    /python3 -m pip install --upgrade/,
  );
  assert.match(element("dialog").textContent, /重启 Notebook/);
  await click("关闭弹窗");
  await click("接入训练器");
  assert.match(element("pre").textContent, /action_mask/);
  const toggle = screen.getByLabelText("使用子任务指令");
  assert.equal(toggle.checked, false);
  fireEvent.click(toggle);
  assert.match(element("pre").textContent, /use_subtasks=True/);
  assert.match(
    element("pre").textContent,
    /preview_instruction = batch\["prompt"\]/,
  );
  fireEvent.click(toggle);
  assert.doesNotMatch(element("pre").textContent, /use_subtasks=True/);
  await click("版本详情");
  assert.ok(screen.getByText(/完整性评分/));
  await click("关联 API Key");
  await screen.findByRole("option", { name: /训练机 · client/ });
  assert.equal(element("dialog a").getAttribute("href"), "/api-keys");
  fireEvent.change(element("dialog select"), { target: { value: "client" } });
  await click("保存关联");
  await until(() => calls.some((call) => call.key.endsWith("/key")));
  assert.deepEqual(calls.find((call) => call.key.endsWith("/key")).body, {
    api_key_id: "client",
  });
  await screen.findByText("训练数据已发布");
  await screen.findByRole("button", { name: "改用环境变量" });
  assert.ok(element("pre").textContent.includes('api_key = "' + secret + '"'));
  assert.doesNotMatch(element("pre").textContent, /PILAS_API_KEY|getpass/);
  await click("接入训练器");
  assert.ok(element("pre").textContent.includes(secret));
  await click("改用环境变量");
  assert.match(element("pre").textContent, /PILAS_API_KEY/);
  assert.ok(!document.body.textContent.includes(secret));
  await click("显示真实 Key");
  await click("更换 API Key");
  await click("解除关联");
  await screen.findByRole("button", { name: "关联 API Key" });
  assert.ok(!document.body.textContent.includes(secret));
  assert.equal(
    calls.filter((entry) => entry.key.endsWith("/display")).length,
    1,
  );
});

/** 普通成员引用其他成员的 Key 时，示例只能通过环境变量取值。 */
test("关联的 Key 无权查看时仍可使用环境变量", async (t) => {
  mount(
    t,
    h(TrainingGuide),
    {
      "GET /internal/datasets": { items: [] },
      "GET /internal/training/plans/released": {
        ...plan,
        plan_id: "released",
        api_key_id: "shared",
      },
      "POST /internal/tokens/shared/display": [
        { id: "shared", name: "共享", state: "private" },
      ],
    },
    "/training-api?release=released",
  );
  await screen.findByText(/仅 Key 创建人/);
  assert.match(element("pre").textContent, /PILAS_API_KEY/);
  assert.equal(screen.queryByRole("button", { name: "显示真实 Key" }), null);
});

/** 模型指南只列同类型可调用的固定版本，可从多个版本中准确选中一个。 */
test("模型接入指南按模板切换并跳转", async (t) => {
  const { navigation } = mount(
    t,
    h(TrainingGuide),
    {
      "GET /internal/datasets": { items: [] },
      "GET /internal/training/plans": [
        { ...plan, plan_id: "earlier", version: 1 },
        { ...plan, plan_id: "pi" },
        { ...plan, plan_id: "bot1", template: "lingbot" },
        { ...plan, plan_id: "bot2", template: "lingbot" },
      ],
    },
    "/training-api?view=guide",
  );
  const initialVersion = await screen.findByRole("combobox");
  assert.equal(initialVersion.value, "pi");
  await click("灵波 LingBot-VLA");
  const select = await screen.findByRole("combobox");
  assert.equal(select.options.length, 2);
  assert.match(element("pre").textContent, /lingbot_input/);
  fireEvent.change(select, { target: { value: "bot2" } });
  await click("调用数据集");
  assert.deepEqual(navigation, ["/training-api?release=bot2"]);
  await click("π0.7");
  assert.equal(screen.getByRole("combobox").options.length, 1);
  assert.match(element("pre").textContent, /pi07_input/);
  await click("通用 Python");
  assert.equal(screen.queryByRole("combobox"), null);
  assert.match(element("pre").textContent, /episode\(0\).frame/);
});

/** 权限错误时不得回退到别的发布。重试只读取原版本，缺失控制动作时隐藏训练批次。 */
test("版本读取失败可重试，缺动作只能读帧", async (t) => {
  let attempts = 0;
  mount(
    t,
    h(TrainingGuide),
    {
      "GET /internal/datasets": { items: [] },
      "GET /internal/training/plans/frames": () =>
        ++attempts === 1
          ? failure(404, "未找到发布记录")
          : {
              ...plan,
              plan_id: "frames",
              quality: { ...plan.quality, action: 0 },
              template: "python",
              sources: [
                {
                  ...source,
                  export_issues: ["缺少控制动作"],
                  profile: { ...source.profile, action: null },
                },
              ],
            },
    },
    "/training-api?release=frames",
  );
  await screen.findByText("未找到发布记录");
  assert.equal(screen.queryByRole("button", { name: "关联 API Key" }), null);
  await click("重试");
  await screen.findByText("训练数据已发布");
  assert.match(element("pre").textContent, /frame\(0\)/);
  await click("接入训练器");
  await screen.findByText(/这个版本缺少状态或控制动作/);
  await screen.findByText(/方块入盒 · 缺少控制动作/);
  assert.equal(screen.queryByText(/导出 LeRobot V3/), null);
  assert.equal(
    screen.queryByRole("button", { name: "复制训练批次代码" }),
    null,
  );
});
