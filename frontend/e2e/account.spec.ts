import { expect, test } from "@playwright/test";
import { credentials, loginAsMember, submitLogin } from "./login";

/** 验证成员会话、深链接恢复和注销。 */
test("未登录打开算子详情先进入登录页，退出后清除 Cookie", async ({
  page,
  context,
}) => {
  const deepLink = "/operators/hello_world";
  await page.goto(deepLink);
  await expect(
    page.getByRole("heading", { name: "登录 PI-LAS" }),
  ).toBeVisible();
  expect(new URL(page.url()).searchParams.get("next")).toBe(deepLink);
  const { email, password } = credentials();
  await submitLogin(page, email, "错误的浏览器测试密码");
  // Next.js 也渲染路由播报器，只检查登录表单内的错误提示。
  await expect(page.locator("form").getByRole("alert")).toHaveText(
    "邮箱或密码不正确",
  );
  await submitLogin(page, email, password);
  await expect(page).toHaveURL(deepLink);
  await expect
    .poll(async () =>
      (await context.cookies()).some(({ name }) => name === "pilas_session"),
    )
    .toBe(true);
  await page.goto("/operators");
  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page).toHaveURL("/login");
  expect(
    (await context.cookies()).some(({ name }) => name === "pilas_session"),
  ).toBe(false);
});

/** 验证成员没有签发入口，退出后由管理员签发和撤销共享服务令牌。 */
test("仅管理员可签发和撤销API Key", async ({ page }) => {
  await loginAsMember(page);
  await expect(
    page.getByRole("link", { name: "Hello World API 接入" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "API Keys", exact: true }),
  ).toHaveCount(0);
  expect((await page.request.get("/internal/admin/tokens")).status()).toBe(403);
  await page.goto("/api-keys");
  await expect(page).toHaveURL("/operators");
  const email = process.env.PILAS_ADMIN_E2E_EMAIL;
  const password = process.env.PILAS_ADMIN_E2E_PASSWORD;
  if (!email || !password) throw new Error("请配置隔离平台测试账号");
  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page).toHaveURL("/login");
  await page.goto("/api-keys");
  await submitLogin(page, email, password);
  await expect(page).toHaveURL("/api-keys");
  await expect(
    page
      .getByRole("navigation", { name: "工作台" })
      .getByRole("link", { name: "API Keys" }),
  ).toHaveAttribute("aria-current", "page");
  const credentialsPanel = page.getByRole("region", { name: "API Key 列表" });
  await page.getByRole("button", { name: "生成 API Key" }).click();
  const name = "浏览器 API Key " + crypto.randomUUID().slice(0, 8);
  const form = page.getByRole("dialog", { name: "生成 API Key" });
  await form.getByLabel("API Key 名称").fill(name);
  await expect(form.getByRole("checkbox")).toHaveCount(0);
  await form.getByRole("button", { name: "生成 API Key" }).click();
  const issued = page.getByRole("dialog", { name: "API Key 已生成" });
  await expect(issued.getByRole("status")).toContainText("仅显示一次");
  await expect(issued.locator("code")).not.toBeEmpty();
  await issued.getByRole("button", { name: "完成" }).click();
  const row = credentialsPanel.getByRole("row").filter({ hasText: name });
  await expect(row).toContainText("客户 API");
  await expect(row.locator("code")).toHaveCount(0);
  await row.getByRole("button", { name: "撤销 API Key" }).click();
  await page.getByRole("button", { name: "确认撤销" }).click();
  await expect(row).toHaveCount(0);
  const removed = await page.goto("/admin/tokens");
  expect(removed?.status()).toBe(404);
});
