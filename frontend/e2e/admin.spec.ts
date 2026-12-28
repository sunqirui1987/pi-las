import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { submitLogin } from "./login";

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
    purpose: "recording",
    disabled: false,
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
        purpose: "recording",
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
  await expect(page).toHaveURL("/operators");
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

/** 使用真实网关添加、编辑、停用和启用结果存储，并核对录制列表的用途隔离。 */
test("结果存储单独配置并保留启停状态", async ({ page }) => {
  const prefix = "results/" + randomUUID() + "/";
  const endpoint = "https://s3.cn-south-1.qiniucs.com";
  await adminLogin(page, "/admin/storage");
  await page.getByRole("button", { name: "添加结果存储" }).click();
  const form = page.getByRole("dialog", { name: "添加结果存储" });
  const save = page.getByRole("button", { name: "保存连接" });
  await expect(form.getByLabel("下载域名", { exact: true })).toHaveCount(0);
  await expect(form.getByLabel("S3 区域端点")).toHaveAttribute("required");
  await form.getByLabel("空间", { exact: true }).fill("samples");
  await form.getByLabel("目录前缀").fill(prefix);
  await form.getByLabel("S3 区域端点").fill(endpoint);
  await form.getByLabel("Access Key").fill(randomUUID());
  await form.getByLabel("Secret Key").fill(randomUUID());
  await save.click();

  const table = page.getByRole("table", { name: "结果存储" });
  const row = table.getByRole("row").filter({ hasText: prefix });
  await expect(row).toContainText("已启用");
  await expect(
    page.getByRole("table", { name: "录制来源" }).getByText(prefix),
  ).toHaveCount(0);

  await row.getByRole("button", { name: "停用" }).click();
  await page.getByRole("button", { name: "确认修改" }).click();
  await expect(row).toContainText("已停用");
  await row.getByRole("button", { name: "配置" }).click();
  const edit = page.getByRole("dialog", { name: "配置结果存储" });
  await expect(edit.getByLabel("S3 区域端点")).toHaveValue(endpoint);
  await expect(edit.getByLabel("目录前缀")).toHaveAttribute("readonly");
  await edit.getByLabel("S3 区域端点").fill("https://s3.cn-east-1.qiniucs.com");
  await save.click();
  await expect(edit).toHaveCount(0);
  await page.reload();
  await expect(row).toContainText("已停用");
  await row.getByRole("button", { name: "启用" }).click();
  await page.getByRole("button", { name: "确认修改" }).click();
  await expect(row).toContainText("已启用");
});

/** 验证下载字段的宽窄排版、出错定位和修正后重试。 */
test("存储弹窗独立滚动并提示 S3 地址填错位置", async ({ page }) => {
  await adminLogin(page, "/admin/storage");
  await page.getByRole("button", { name: "添加录制来源" }).click();
  const dialog = page.getByRole("dialog", { name: "添加录制来源" });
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

/** 管理员保存和刷新后可读密钥；换地址时表单不沿用旧密钥。 */
test("Modelink 配置保存和刷新后回填 API Key", async ({ page }) => {
  const url = "https://api.modelink.ai/v1";
  await adminLogin(page, "/admin");
  await page.getByRole("link", { name: "大模型配置" }).click();
  await expect(page).toHaveURL("/admin/model-connection");
  await page.setViewportSize({ width: 390, height: 844 });
  const address = page.getByLabel("API Base URL");
  const key = page.getByRole("textbox", { name: "API Key", exact: true });
  const model = page.getByLabel("默认视频模型（选填）");
  const save = page.getByRole("button", { name: "保存大模型配置" });
  const alert = page.locator("form").getByRole("alert");
  const replacement = randomUUID();
  await address.fill("https://api.modelink.ai/");
  await key.fill(replacement);
  await save.click();
  await expect(alert).toContainText("Modelink 的 API Base URL 缺少 /v1");
  await expect(key).toHaveValue(replacement);
  await address.fill(url + "/chat/completions");
  await key.fill(replacement);
  await save.click();
  await expect(alert).toContainText("不要包含 /chat/completions");
  await expect(key).toHaveValue(replacement);
  await page.getByRole("button", { name: "填入 Modelink 地址" }).click();
  await expect(address).toHaveValue(url);
  await expect(save).toBeInViewport({ ratio: 1 });
  const original = randomUUID();
  await key.fill(original);
  await model.fill("fixture-video-model");
  await save.click();
  await expect(page.getByText("配置已保存。", { exact: true })).toBeVisible();
  await expect(page.getByText("已配置", { exact: true })).toBeVisible();
  await expect(key).toHaveValue(original);
  await address.fill(url + "/");
  await expect(page.getByText("配置已保存。", { exact: true })).toHaveCount(0);
  await expect(key).not.toHaveAttribute("required");
  await expect(key).toHaveValue(original);
  await model.fill("updated-fixture-model");
  const preferenceSave = page.waitForRequest(
    (request) =>
      new URL(request.url()).pathname === "/internal/admin/model-connection" &&
      request.method() === "PUT",
  );
  await save.click();
  expect((await preferenceSave).postDataJSON()).toMatchObject({ api_key: "" });
  await expect(page.getByText("配置已保存。", { exact: true })).toBeVisible();
  await expect(address).toHaveValue(url);
  await page.reload();
  await expect(address).toHaveValue(url);
  await expect(key).toHaveValue(original);
  await expect(model).toHaveValue("updated-fixture-model");
  const settings = await page.request.get("/internal/admin/model-connection");
  expect(await settings.json()).toEqual({
    base_url: url,
    api_key: original,
    configured: true,
    default_model: "updated-fixture-model",
  });
  await address.fill("https://another-model.example.test/v1");
  await expect(key).toBeEmpty();
  await save.click();
  await expect(key).toBeFocused();
  await expect(key).toHaveAccessibleDescription(/更换地址/);
  await address.fill(url);
  await expect(key).toHaveValue(original);
  await address.fill("http://another-model.example.test/v1");
  await key.fill(replacement);
  await save.click();
  await expect(alert).toContainText("HTTPS Base URL");
  await expect(key).toHaveValue(replacement);
  expect((await page.goto("/admin/operators"))?.status()).toBe(404);
});
