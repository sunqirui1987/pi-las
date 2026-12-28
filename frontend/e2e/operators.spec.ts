/** 验证目录、在线测试编辑和原回执恢复。模型失败通过浏览器替身模拟。 */
import { expect, test, type Page } from "@playwright/test";
import { loginAsMember, submitLogin } from "./login";

/** 测试所用的独立算子路径和管理员任务入口。 */
const helloPath = "/operators/hello_world";
const videoPath = "/operators/embodied_object_recognition";
const actionPath = "/operators/embodied_action_timeline";
const sopPath = "/operators/embodied_sop_timeline";
const adminSubmit = "**/internal/admin/operators/submit";
const adminPoll = "**/internal/admin/operators/poll";
const exampleVideo =
  "https://las-ai-cn-beijing-online.tos-cn-beijing.volces.com/operator_cards_serving/public/online/las_embodied_caption/v1/main_480p.mp4";

/** 使用隔离管理员进入指定的在线测试。 */
async function openAdminTest(page: Page, path: string) {
  const email = process.env.PILAS_ADMIN_E2E_EMAIL;
  const password = process.env.PILAS_ADMIN_E2E_PASSWORD;
  if (!email || !password) throw new Error("请配置隔离平台测试账号");
  await page.goto(path + "?view=test");
  await submitLogin(page, email, password);
  await expect(
    page.getByRole("heading", { name: "在线测试", exact: true }),
  ).toBeVisible();
}

/** 目录经过真实接口分页，按 ID 筛选，并打开窄屏详情。 */
test("算子广场分页、搜索并按 ID 打开详情", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const cursors: string[] = [];
  await page.route(
    (url) => url.pathname === "/internal/operators",
    async (route) => {
      const url = new URL(route.request().url());
      cursors.push(url.searchParams.get("cursor") ?? "");
      url.searchParams.set("limit", "2");
      await route.fulfill({ response: await route.fetch({ url: url.href }) });
    },
  );
  await loginAsMember(page);
  await expect(page.getByRole("article")).toHaveCount(4);
  expect(cursors.some(Boolean)).toBe(true);
  await page.getByRole("button", { name: "视频理解 3" }).click();
  await page
    .getByRole("searchbox", { name: "搜索算子" })
    .fill("EMBODIED_OBJECT");
  await expect(page.getByRole("article")).toHaveCount(1);
  await page.getByRole("link", { name: "交互物品识别 API 接入" }).click();
  await expect(page).toHaveURL(videoPath);
  const table = page.getByRole("region", { name: "请求参数表" });
  await table.getByRole("button", { name: "data 子字段" }).click();
  await expect(
    table.getByRole("rowheader", { name: "video_url" }),
  ).toBeVisible();
  await expect(
    table.getByRole("rowheader", { name: "operator_version" }),
  ).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
  await page.getByRole("link", { name: "在线测试", exact: true }).click();
  await expect(page.getByText("暂不能提交")).toHaveCount(0);
  const editor = page.getByRole("textbox", { name: "输入 JSON" });
  await expect(editor).toBeEditable();
  await expect(editor).toHaveValue(/"video_url"/);
  await expect(page.getByRole("button", { name: "运行测试" })).toBeEnabled();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
});

/** 通过真实任务结算，仅模拟第一次浏览器轮询失败。 */
test("Hello 测试成功后查询和刷新都只使用原回执", async ({ page }) => {
  let attempts = 0;
  const polled: string[] = [];
  await page.route(/operators\/submit$/, async (route) => {
    attempts++;
    expect(route.request().postDataJSON()).toEqual({
      operator_id: "hello_world",
      data: "Browser Robo",
    });
    await route.continue();
  });
  await page.route(/operators\/poll$/, async (route) => {
    polled.push(route.request().postDataJSON().task_id);
    if (polled.length === 1) {
      await route.fulfill({ status: 503, json: {} });
      return;
    }
    await route.continue();
  });
  await openAdminTest(page, helloPath);
  const editor = page.getByRole("textbox", { name: "输入 JSON" });
  await expect(editor).toHaveValue('"机器人"');
  await editor.fill('"Browser Robo"');
  await page.getByRole("button", { name: "运行测试" }).click();
  await page.getByRole("button", { name: "重试查询" }).click();
  await expect(page.getByText(/Hello, Browser Robo!/)).toBeVisible();
  const task = new URL(page.url()).searchParams.get("task");
  expect(task).toMatch(/^task_/);
  const before = polled.length;
  await page.reload();
  await expect(page.getByText(/Hello, Browser Robo!/)).toBeVisible();
  expect(attempts).toBe(1);
  expect(polled.length).toBeGreaterThan(before);
  expect(new Set(polled)).toEqual(new Set([task]));
});

/** 无模型连接时仍可编辑；语法错误在确认前阻止提交。 */
test("模型未配置也能编辑 JSON，校验和提交失败都保留原文", async ({ page }) => {
  let attempts = 0;
  await page.route(adminSubmit, async (route) => {
    attempts++;
    await route.continue();
  });
  await openAdminTest(page, actionPath);
  const feedback = page
    .getByRole("region", { name: "在线测试" })
    .getByRole("alert");
  const editor = page.getByRole("textbox", { name: "输入 JSON" });
  const send = page.getByRole("button", { name: "运行测试" });
  await expect(editor).toHaveValue(/"model_name": ""/);
  expect(JSON.parse(await editor.inputValue())).toMatchObject({
    fps: 1,
    start: 0,
    video_url: exampleVideo,
    prompt_context: expect.stringContaining("Handover"),
    query: expect.stringContaining("落点不明"),
  });
  await expect(page.getByText("暂不能提交")).toHaveCount(0);
  await expect(page.getByRole("link", { name: /大模型配置/ })).toHaveCount(0);
  const incomplete = '{"model_name":';
  await editor.fill(incomplete);
  await send.click();
  await expect(feedback).toHaveText("请输入有效的 JSON。");
  await expect(editor).toHaveValue(incomplete);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(attempts).toBe(0);

  const data = {
    video_url: "https://video.example.test/sample.mp4?sig=fixture",
    model_name: "fixture-model",
    fps: 2.5,
  };
  const draft = JSON.stringify(data, null, 2);
  await editor.fill(draft);
  await expect(feedback).toHaveCount(0);
  const submit = page.waitForRequest(adminSubmit);
  await send.click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "确认并运行" })
    .click();
  const request = await submit;
  expect(request.postDataJSON().data).toEqual(data);
  await expect(feedback).toHaveText("未配置模型连接。");
  await expect(page).not.toHaveURL(/task=/);
  await expect(editor).toHaveValue(draft);
  await editor.fill(draft.replace("fixture-model", "updated-model"));
  await expect(feedback).toHaveCount(0);
});

/** 交互物品和 SOP 共用公开视频，并各自预填符合契约的字段。 */
test("三个视频算子共用双臂清理桌面样例", async ({ page }) => {
  await openAdminTest(page, videoPath);
  const editor = page.getByRole("textbox", { name: "输入 JSON" });
  await expect(editor).toHaveValue(/fixed_camera/);
  expect(JSON.parse(await editor.inputValue())).toMatchObject({
    video_url: exampleVideo,
    view: "fixed_camera",
    query: expect.stringContaining("原编号"),
  });

  await page.goto(sopPath + "?view=test");
  await expect(editor).toHaveValue(/"candidates"/);
  expect(JSON.parse(await editor.inputValue())).toMatchObject({
    video_url: exampleVideo,
    candidates: expect.arrayContaining(["从桌面夹起绿色塑料瓶"]),
    query: expect.stringContaining("落点"),
  });
});

/** 视频失败时保留输入；未确认受理必须使用原正文及原幂等键。 */
test("视频测试失败可修改 JSON，外发须重新确认", async ({ page }) => {
  const originalID = "task_" + "1".repeat(32);
  const nextID = "task_" + "2".repeat(32);
  const sent: { key: string | undefined; body: string | null }[] = [];
  await page.route(adminSubmit, async (route) => {
    sent.push({
      key: route.request().headers()["idempotency-key"],
      body: route.request().postData(),
    });
    if (sent.length === 1) {
      await route.fulfill({ status: 503, json: {} });
      return;
    }
    const id = sent.length === 2 ? originalID : nextID;
    await route.fulfill({
      status: 202,
      json: { metadata: { task_id: id, task_status: "PENDING" } },
    });
  });
  await page.route(adminPoll, async (route) => {
    const { task_id } = route.request().postDataJSON();
    const failure = task_id === originalID;
    await route.fulfill({
      json: {
        metadata: {
          task_id,
          task_status: failure ? "FAILED" : "COMPLETED",
          business_code: failure ? "OPERATOR_FAILED" : "0",
          error_msg: failure
            ? "模型服务拒绝请求（HTTP 415）。请换成服务支持的视频格式。"
            : "",
        },
        data: failure ? undefined : { final_summary: '{"objects":[]}' },
      },
    });
  });
  await openAdminTest(page, videoPath);
  const editor = page.getByRole("textbox", { name: "输入 JSON" });
  const send = page.getByRole("button", { name: "运行测试" });
  const dialog = page.getByRole("dialog", { name: "确认发送本次输入" });
  const originalVideo = "https://video.example.test/sample.mp4";
  const draft = JSON.stringify(
    {
      video_url: originalVideo,
      model_name: "fixture-model",
      view: "dual_wrist",
    },
    null,
    2,
  );
  await editor.fill(draft);
  await send.click();
  await dialog.getByRole("button", { name: "取消" }).click();
  await expect(dialog).toBeHidden();
  expect(sent).toHaveLength(0);
  await send.click();
  await dialog.getByRole("button", { name: "确认并运行" }).click();
  await expect(editor).not.toBeEditable();
  await page.getByRole("button", { name: "重试原提交" }).click();
  await expect(
    page.getByRole("alert").filter({ hasText: "HTTP 415" }),
  ).toBeVisible();
  expect(sent[1]).toEqual(sent[0]);
  expect(sent[0].body).toContain(draft);
  await page.getByRole("button", { name: "修改输入" }).click();
  await expect(editor).toHaveValue(draft);
  await expect(page).not.toHaveURL(/task=/);
  const edited = originalVideo.replace("sample.mp4", "new.mp4");
  const revisedDraft = draft.replace(originalVideo, edited);
  await editor.fill(revisedDraft);
  await send.click();
  await expect(dialog).toBeVisible();
  expect(sent).toHaveLength(2);
  await dialog.getByRole("button", { name: "确认并运行" }).click();
  await expect(page.getByText("运行成功")).toBeVisible();
  expect(sent[2].key).not.toBe(sent[0].key);
  expect(sent[2].body).toContain(revisedDraft);
  expect(JSON.parse(sent[2].body ?? "null")).toMatchObject({
    operator_id: "embodied_object_recognition",
    data: {
      video_url: edited,
      model_name: "fixture-model",
      view: "dual_wrist",
    },
    confirm_external: true,
  });
});

/** 候选 SOP 的字符串数组可直接编辑；数字不经浏览器重编码。 */
test("候选 SOP 提交 JSON 原文，保留数组和数字字面量", async ({ page }) => {
  await openAdminTest(page, sopPath);
  const editor = page.getByRole("textbox", { name: "输入 JSON" });
  const sample = JSON.parse(await editor.inputValue());
  expect(sample.candidates.length).toBeGreaterThan(0);
  const draft = JSON.stringify(
    {
      video_url: "https://video.example.test/sop.mp4",
      model_name: "fixture-model",
      candidates: ["拿起纸盒", "放到托盘"],
      fps: 2.5,
    },
    null,
    2,
  ).replace('"fps": 2.5', '"fps": 2.5000000000000001');
  await editor.fill(draft);
  const response = page.waitForResponse(adminSubmit);
  await page.getByRole("button", { name: "运行测试" }).click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "确认并运行" })
    .click();
  const result = await response;
  expect(result.status()).toBe(403);
  expect(result.request().postData()).toContain(draft);
  const { data } = result.request().postDataJSON();
  expect(data.candidates).toEqual(["拿起纸盒", "放到托盘"]);
  expect(data).not.toHaveProperty("end");
});
