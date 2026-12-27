import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { loginAsMember, submitLogin } from "./login";

/** 登录隔离测试工作台，不使用任何真实云端凭证。 */
async function adminLogin(page: Page, path: string) {
  const email = process.env.PILAS_ADMIN_E2E_EMAIL;
  const password = process.env.PILAS_ADMIN_E2E_PASSWORD;
  if (!email || !password) throw new Error("请配置隔离平台测试账号");
  await page.goto(path);
  await expect(page).toHaveURL(/\/login\?next=/);
  await submitLogin(page, email, password);
  await expect(page).toHaveURL(path);
}

/** 平台管理展示成员管理、大模型配置和存储管理。 */
test("平台管理只显示成员、大模型和存储", async ({ page }) => {
  await adminLogin(page, "/admin");
  const links = page.getByRole("navigation", { name: "管理员菜单" });
  await expect(links.getByRole("link")).toHaveText([
    "成员管理",
    "大模型配置",
    "存储管理",
  ]);
});

/** 共享存储仅在管理区配置，受邀成员仍能选择共享目录。 */
test("受邀成员可用共享源目录，但没有个人存储设置页", async ({ page }) => {
  const suffix = randomUUID().slice(0, 8);
  const email = suffix + "@example.test";
  const password = randomUUID();
  const prefix = "lab/" + suffix + "/";
  await adminLogin(page, "/admin");
  await expect(page.getByRole("link", { name: "数据集存储设置" })).toHaveCount(
    0,
  );
  await page.getByRole("button", { name: "邀请成员" }).click();
  await page.getByLabel("邮箱", { exact: true }).fill(email);
  await page.getByRole("button", { name: "生成邀请链接" }).click();
  const invitation = page.getByLabel("邀请链接");
  await expect(invitation).toBeVisible();
  const link = await invitation.inputValue();
  await page.keyboard.press("Escape");

  await page.getByRole("link", { name: "存储管理", exact: true }).click();
  await expect(page.getByLabel("目标账号")).toHaveCount(0);
  // 浏览器用虚构密钥验证回填流程，真实路由和持久化由 PostgreSQL 集成测试覆盖。
  const connection = {
    id: "kodo_fixture",
    bucket: "samples",
    prefix,
    disabled: false,
    result_only: false,
  };
  let settings = {
    s3_endpoint: "https://samples.s3.cn-south-1.qiniucs.com",
    download_domain: "http://download.example.test",
    access_key: randomUUID(),
    secret_key: randomUUID(),
  };
  const storageDetail = "**/internal/admin/storage/" + connection.id;
  let detailReads = 0;
  let updates = 0;
  await page.route(storageDetail, async (route) => {
    if (route.request().method() === "PUT") {
      const data = route.request().postDataJSON();
      updates++;
      if (updates === 1) {
        expect(data).toMatchObject(settings);
      }
      settings = {
        s3_endpoint: data.s3_endpoint,
        download_domain: data.download_domain,
        access_key: data.access_key,
        secret_key: data.secret_key,
      };
      await route.fulfill({ status: 204 });
      return;
    }
    detailReads++;
    await route.fulfill({ json: settings });
  });
  let saved = false;
  await page.route("**/internal/admin/storage", async (route) => {
    if (route.request().method() === "POST") {
      expect(route.request().postDataJSON()).not.toHaveProperty("allow_upload");
      expect(route.request().postDataJSON()).toMatchObject({
        bucket: connection.bucket,
        prefix,
        ...settings,
      });
      saved = true;
      await route.fulfill({ status: 204 });
      return;
    }
    await route.fulfill({ json: saved ? [connection] : [] });
  });
  await page.getByRole("button", { name: "添加录制来源" }).click();
  await expect(page.getByLabel(/本地上传|上传本地/)).toHaveCount(0);
  await page.getByLabel("空间", { exact: true }).fill("samples");
  await page.getByLabel("目录前缀").fill(prefix);
  const endpoint = page.getByLabel("S3 区域端点");
  const domain = page.getByLabel("下载域名", { exact: true });
  const accessKey = page.getByLabel("Access Key");
  const secretKey = page.getByLabel("Secret Key");
  const save = page.getByRole("button", { name: "保存连接" });
  await endpoint.fill(settings.s3_endpoint);
  await domain.fill(settings.download_domain);
  await accessKey.fill(settings.access_key);
  await secretKey.fill(settings.secret_key);
  await save.click();
  const row = page.getByRole("row").filter({ hasText: prefix });
  await expect(row).toContainText("已启用");
  await expect(
    page.getByRole("columnheader", { name: "客户 API 读取" }),
  ).toHaveCount(0);
  await expect(row.getByRole("button", { name: /API 读取/ })).toHaveCount(0);
  expect(detailReads).toBe(0);
  const configure = row.getByRole("button", { name: "配置", exact: true });
  await configure.click();
  await expect(endpoint).toHaveValue(settings.s3_endpoint);
  await expect(domain).toHaveValue(settings.download_domain);
  await expect(accessKey).toHaveValue(settings.access_key);
  await expect(secretKey).toHaveValue(settings.secret_key);
  await expect(accessKey).toHaveAttribute("type", "text");
  await expect(secretKey).toHaveAttribute("type", "text");
  await expect(
    page.getByRole("button", { name: /(?:显示|隐藏) AK/ }),
  ).toHaveCount(0);
  await save.click();
  await expect(save).toHaveCount(0);

  await configure.click();
  const replacementAK = randomUUID();
  const replacementSK = randomUUID();
  await domain.clear();
  await accessKey.fill(replacementAK);
  await secretKey.fill(replacementSK);
  await save.click();
  await expect(save).toHaveCount(0);
  await configure.click();
  await expect(endpoint).toHaveValue(settings.s3_endpoint);
  await expect(domain).toHaveValue("");
  await expect(accessKey).toHaveValue(replacementAK);
  await expect(secretKey).toHaveValue(replacementSK);
  await page.keyboard.press("Escape");
  expect(updates).toBe(2);
  await page.unroute(storageDetail);
  await page.unroute("**/internal/admin/storage");

  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page).toHaveURL("/login");
  await page.goto(link);
  await page.getByLabel("姓名").fill("共享成员 " + suffix);
  await page.getByLabel("密码").fill(password);
  await page.getByRole("button", { name: "加入工作台" }).click();
  await expect(page).toHaveURL("/login");
  await submitLogin(page, email, password);
  await expect(page).toHaveURL("/workflows");
  await expect(page.getByRole("link", { name: "平台管理" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "数据集存储设置" })).toHaveCount(
    0,
  );
  const locations = await page.request.get("/internal/datasets/locations");
  expect(locations.ok()).toBe(true);
  await page.route("**/internal/datasets/locations", (route) =>
    route.fulfill({
      json: {
        items: [{ connection_id: connection.id, bucket: "samples", prefix }],
      },
    }),
  );
  await page.getByRole("link", { name: "数据集", exact: true }).click();
  await page.getByRole("button", { name: "登记录制", exact: true }).click();
  await expect(page.getByLabel("录制来源")).toContainText(prefix);
  expect((await page.request.get("/internal/storage")).status()).toBe(404);
  for (const path of [
    "storage",
    "storage/" + connection.id,
    "model-connection",
    "users",
  ]) {
    expect((await page.request.get("/internal/admin/" + path)).status()).toBe(
      403,
    );
  }
});

/** 验证下载字段的宽窄排版、出错定位和修正后重试。 */
test("存储弹窗独立滚动并提示 S3 地址填错位置", async ({ page }) => {
  await adminLogin(page, "/admin/storage");
  await page.getByRole("button", { name: "添加结果保存区" }).click();
  const dialog = page.getByRole("dialog", { name: "添加结果保存区" });
  const body = dialog.locator(".modal-body");
  const close = dialog.getByRole("button", { name: "关闭弹窗" });
  const save = dialog.getByRole("button", { name: "保存连接" });
  const endpoint = dialog.getByLabel("S3 区域端点");
  const domain = dialog.getByLabel("下载域名", { exact: true });
  await expect(endpoint).toHaveAccessibleDescription(/七牛官方 S3/);
  const wideEndpoint = await endpoint.boundingBox();
  const wideDomain = await domain.boundingBox();
  expect(wideEndpoint).not.toBeNull();
  expect(wideDomain).not.toBeNull();
  expect(wideDomain?.y).toBe(wideEndpoint?.y);
  expect(wideDomain!.x).toBeGreaterThan(wideEndpoint!.x);

  await page.setViewportSize({ width: 390, height: 540 });
  const narrowEndpoint = await endpoint.boundingBox();
  const narrowDomain = await domain.boundingBox();
  expect(narrowEndpoint).not.toBeNull();
  expect(narrowDomain).not.toBeNull();
  expect(narrowDomain?.x).toBe(narrowEndpoint?.x);
  expect(narrowDomain!.y).toBeGreaterThan(narrowEndpoint!.y);
  await expect(close).toBeInViewport({ ratio: 1 });
  await expect(save).toBeInViewport({ ratio: 1 });
  expect(await body.evaluate((element) => element.scrollWidth)).toBe(
    await body.evaluate((element) => element.clientWidth),
  );

  await dialog.getByLabel("空间", { exact: true }).fill("samples");
  await dialog.getByLabel("目录前缀").fill("results/");
  const regionalEndpoint = "https://s3.cn-south-1.qiniucs.com";
  await endpoint.fill(regionalEndpoint);
  await domain.fill("http://samples.s3.cn-south-1.qiniucs.com");
  await dialog.getByLabel("Access Key").fill(randomUUID());
  await dialog.getByLabel("Secret Key").fill(randomUUID());
  expect(await body.evaluate((element) => element.scrollTop)).toBeGreaterThan(
    0,
  );
  await expect(close).toBeInViewport({ ratio: 1 });
  await expect(save).toBeInViewport({ ratio: 1 });

  // 两个地址字段均经真实网关解析；错误发生在任何云端请求之前。
  await save.click();
  await expect(
    dialog
      .getByRole("alert")
      .filter({ hasText: "请将七牛 S3 地址填在 S3 区域端点一栏" }),
  ).toBeInViewport({ ratio: 1 });
  await expect(domain).toBeFocused();
  await expect(domain).toHaveAttribute("aria-invalid", "true");
  await expect(domain).toHaveAccessibleDescription(/请将七牛 S3 地址填在/);
  await expect(save).toBeEnabled();
  await expect(save).toBeInViewport({ ratio: 1 });

  await domain.clear();
  await expect(domain).toBeEmpty();
  await expect(endpoint).toHaveValue(regionalEndpoint);
  await expect(dialog.getByRole("alert")).toHaveCount(0);
  await endpoint.fill("https://other.s3.cn-south-1.qiniucs.com");
  await save.click();
  await expect(dialog.getByRole("alert")).toHaveText(
    "S3 端点中的空间必须与配置空间一致",
  );
  await expect(endpoint).toBeFocused();

  // 用模拟保存核对修正后的请求，不使用真实云端凭证。
  await page.route("**/internal/admin/storage", async (route) => {
    if (route.request().method() !== "POST") {
      await route.continue();
      return;
    }
    expect(route.request().postDataJSON()).toMatchObject({
      s3_endpoint: regionalEndpoint,
      download_domain: "",
    });
    await route.fulfill({ status: 204 });
  });
  await endpoint.fill(regionalEndpoint);
  await save.click();
  await expect(dialog).toHaveCount(0);
});

/** 模型连接只允许管理员更新，密钥不回显也不允许跨地址复用。 */
test("管理员可以填入 Modelink 地址，API Key 不回显", async ({ page }) => {
  const url = "https://api.modelink.ai/v1";
  await adminLogin(page, "/admin");
  await page.getByRole("link", { name: "大模型配置" }).click();
  await expect(page).toHaveURL("/admin/model-connection");
  await page.setViewportSize({ width: 390, height: 844 });
  const address = page.getByLabel("API Base URL");
  const key = page.getByLabel("API Key", { exact: true });
  const save = page.getByRole("button", { name: "保存大模型配置" });
  await page.getByRole("button", { name: "填入 Modelink 地址" }).click();
  await expect(address).toHaveValue(url);
  await expect(save).toBeInViewport({ ratio: 1 });
  await expect(key).toHaveAttribute("type", "password");
  await key.fill(randomUUID());
  await save.click();
  await expect(page.getByText("配置已保存。", { exact: true })).toBeVisible();
  await expect(page.getByText("已配置", { exact: true })).toBeVisible();
  await expect(key).toBeEmpty();
  await address.fill(url + "/");
  await expect(page.getByText("配置已保存。", { exact: true })).toHaveCount(0);
  await expect(key).not.toHaveAttribute("required");
  await save.click();
  await expect(page.getByText("配置已保存。", { exact: true })).toBeVisible();
  await expect(address).toHaveValue(url);
  await page.reload();
  await expect(address).toHaveValue(url);
  await expect(key).toBeEmpty();
  const settings = await page.request.get("/internal/admin/model-connection");
  expect(await settings.json()).toEqual({ base_url: url, configured: true });
  await address.fill("https://another-model.example.test/v1");
  await save.click();
  await expect(key).toBeFocused();
  await expect(key).toHaveAccessibleDescription(/更换地址/);
  await address.fill("http://another-model.example.test/v1");
  const replacement = randomUUID();
  await key.fill(replacement);
  await save.click();
  await expect(page.locator("form").getByRole("alert")).toContainText(
    "HTTPS Base URL",
  );
  await expect(key).toHaveValue(replacement);
  expect((await page.goto("/admin/operators"))?.status()).toBe(404);
});

/** 路径使用代码算子固定版本；回执 ID 专用于浏览器替身。 */
const captionPath = "/operators/las_embodied_caption/versions/v1";
const captionRunID = "run_0123456789abcdef0123456789abcdef";

/** 用回执替身验证弹窗逐次外发确认、一次提交和刷新后恢复。 */
test("具身语义标注详情使用完整数据集并恢复测试回执", async ({ page }) => {
  const endpoint = "/internal/admin" + captionPath + "/runs";
  let submitted = 0;
  let queried = 0;
  await page.route("**/internal/datasets?*", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            dataset_id: "input_one",
            name: "合成录制",
            format: "LEROBOT_V3",
            source: "KODO",
          },
          {
            dataset_id: "input_two",
            name: "另一录制",
            format: "LEROBOT_V3",
            source: "KODO",
          },
        ],
      },
    }),
  );
  await page.route("**/internal/datasets/result-locations", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            connection_id: "target_one",
            bucket: "isolated",
            prefix: "results/",
          },
        ],
      },
    }),
  );
  await page.route("**" + endpoint, async (route) => {
    expect(route.request().method()).toBe("POST");
    expect(route.request().headers()["idempotency-key"]).toBeTruthy();
    expect(route.request().postDataJSON()).toEqual({
      dataset_id: "input_two",
      result_connection_id: "target_one",
      confirm_external: true,
      parameters: { fps: 6 },
    });
    submitted++;
    await route.fulfill({
      status: 202,
      json: { run_id: captionRunID, status: "QUEUED", steps: [] },
    });
  });
  await page.route("**" + endpoint + "/" + captionRunID, async (route) => {
    queried++;
    await route.fulfill({
      json: {
        run_id: captionRunID,
        status: "SUCCEEDED",
        steps: [],
        output: {
          dataset_id: "isolated_output",
          snapshot_id: "isolated_snapshot",
          episode_count: 2,
        },
      },
    });
  });
  await adminLogin(page, captionPath);
  await expect(
    page.getByText("doubao-seed-2-1-pro-260628", { exact: false }),
  ).toBeVisible();
  await page.getByRole("button", { name: "测试算子" }).click();
  const dialog = page.getByRole("dialog", { name: "测试算子" });
  const start = dialog.getByRole("button", { name: "运行测试" });
  const input = dialog.getByRole("combobox", { name: "输入数据集" });
  const consent = dialog.getByRole("checkbox");
  await input.selectOption("input_one");
  await dialog
    .getByRole("combobox", { name: "结果保存区" })
    .selectOption("target_one");
  await expect(start).toBeDisabled();
  await consent.check();
  await input.selectOption("input_two");
  await expect(start).toBeDisabled();
  await consent.check();
  await dialog.getByLabel("模型采样帧率（FPS）").fill("6");
  await expect(start).toBeDisabled();
  await consent.check();
  await start.click();
  await expect(page).toHaveURL(captionPath + "?run=" + captionRunID);
  await expect(dialog.getByRole("status")).toContainText("2 条 Episode");
  await page.reload();
  await expect(dialog.getByRole("status")).toContainText("isolated_output");
  expect(submitted).toBe(1);
  expect(queried).toBeGreaterThanOrEqual(2);
});

/** 本地算子使用通用参数表单；失败回执与可独立滚动的日志在宽屏并排。 */
test("Hello World 测试失败时并排显示诊断和滚动日志", async ({ page }) => {
  const path = "/operators/hello_world/versions/v1";
  const endpoint = "/internal/admin" + path + "/runs";
  const runID = "run_0123456789abcdef0123456789abcdee";
  const diagnostic = "结果区回读失败。下载地址的 HTTPS 证书校验失败";
  const at = "2026-12-27T01:07:07Z";
  const events = Array.from({ length: 25 }, (_, i) => ({
    sequence: i + 1,
    code: i < 23 ? "executing" : i === 23 ? "saving_output" : "failed",
    at,
  }));
  let visibleEvents = events.slice(-7);
  let submissions = 0;
  await page.route("**/internal/datasets?*", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            dataset_id: "local_sample",
            name: "合成录制",
            format: "LEROBOT_V3",
            source: "KODO",
          },
        ],
      },
    }),
  );
  await page.route("**/internal/datasets/result-locations", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            connection_id: "local_target",
            bucket: "isolated",
            prefix: "results/",
          },
        ],
      },
    }),
  );
  await page.route("**" + endpoint, async (route) => {
    expect(route.request().postDataJSON()).toMatchObject({
      parameters: { message: "检查结果区" },
      confirm_external: false,
    });
    submissions++;
    await route.fulfill({
      status: 202,
      json: { run_id: runID, status: "QUEUED", steps: [] },
    });
  });
  await page.route("**" + endpoint + "/" + runID, (route) =>
    route.fulfill({
      json: {
        run_id: runID,
        status: "FAILED",
        steps: [],
        error: {
          message: diagnostic,
          code: "STORAGE_UNAVAILABLE",
          field: "download_domain",
          request_id: "out_fixture",
        },
        events: visibleEvents,
      },
    }),
  );

  await adminLogin(page, path);
  await page.getByRole("button", { name: "测试算子" }).click();
  const dialog = page.getByRole("dialog", { name: "测试算子" });
  await expect(dialog.getByRole("checkbox")).toHaveCount(0);
  await dialog.getByLabel("输入数据集").selectOption("local_sample");
  await dialog.getByLabel("结果保存区").selectOption("local_target");
  const message = dialog.getByRole("textbox", { name: "留言" });
  await message.fill("检查结果区");
  const labelBox = (await dialog
    .getByText("留言", { exact: true })
    .boundingBox())!;
  const messageBox = (await message.boundingBox())!;
  expect(labelBox.y + labelBox.height).toBeLessThanOrEqual(messageBox.y);
  await dialog.getByRole("button", { name: "运行测试" }).click();

  const status = dialog.getByRole("status");
  const logTitle = dialog.getByRole("heading", { name: "执行日志" });
  const log = dialog.getByRole("region", { name: "日志列表" });
  await expect(status).toContainText("失败位置：保存并校验测试产物");
  await expect(dialog.getByText(diagnostic)).toBeVisible();
  await expect(
    dialog.getByRole("link", { name: "打开存储管理" }),
  ).toHaveAttribute("href", "/admin/storage");
  await expect(log.getByRole("listitem")).toHaveCount(visibleEvents.length);
  const summaryBox = (await status.boundingBox())!;
  const logHeadingBox = (await logTitle.boundingBox())!;
  expect(logHeadingBox.x).toBeGreaterThan(summaryBox.x + summaryBox.width);
  const dialogHeight = await dialog.evaluate((element) => element.clientHeight);
  const logHeight = await log.evaluate((element) => element.clientHeight);
  expect(
    await log.evaluate((element) => getComputedStyle(element).overflowY),
  ).toBe("scroll");

  visibleEvents = events;
  await page.reload();
  await expect(log.getByRole("listitem")).toHaveCount(events.length);
  expect(await dialog.evaluate((element) => element.clientHeight)).toBe(
    dialogHeight,
  );
  expect(await log.evaluate((element) => element.clientHeight)).toBe(logHeight);
  expect(await log.evaluate((element) => element.scrollHeight)).toBeGreaterThan(
    logHeight,
  );
  await log.focus();
  await page.keyboard.press("End");
  await expect(log.getByRole("listitem").last()).toBeInViewport();
  await expect(logTitle).toBeInViewport();
  await expect(
    dialog.getByRole("heading", { name: "测试算子" }),
  ).toBeInViewport();
  await expect(
    dialog.getByRole("button", { name: "新建测试" }),
  ).toBeInViewport();
  expect(await dialog.evaluate((element) => element.scrollTop)).toBe(0);

  await page.setViewportSize({ width: 440, height: 720 });
  const mobileStatus = (await status.boundingBox())!;
  const mobileLog = (await logTitle.boundingBox())!;
  expect(mobileLog.y).toBeGreaterThan(mobileStatus.y + mobileStatus.height);
  expect(Math.abs(mobileLog.x - mobileStatus.x)).toBeLessThan(20);
  await page.reload();
  await expect(status).toContainText(runID);
  expect(submissions).toBe(1);
});

/** 成员可看代码算子详情，无独立测试或模型配置权限。 */
test("成员只能读取公开算子详情", async ({ page }) => {
  await loginAsMember(page);
  await page.goto(captionPath + "?run=" + captionRunID);
  await expect(
    page.getByRole("heading", { name: "具身语义标注" }),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "测试算子" })).toHaveCount(0);
  expect(
    (await page.request.get("/internal/admin/model-connection")).status(),
  ).toBe(403);
});
