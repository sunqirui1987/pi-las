import { expect, type Page } from "@playwright/test";

/** 读取隔离测试账号，不在浏览器测试中存放固定管理员密码。 */
export function credentials() {
  const email = process.env.PILAS_E2E_EMAIL;
  const password = process.env.PILAS_E2E_PASSWORD;
  if (!email || !password) throw new Error("请设置隔离测试账号和密码");
  return { email, password };
}

/** 从登录页提交真实表单，由服务器而非测试注入会话 Cookie。 */
export async function submitLogin(page: Page, email: string, password: string) {
  await page.getByLabel("邮箱", { exact: true }).fill(email);
  await page.getByLabel("密码", { exact: true }).fill(password);
  await page.getByRole("button", { name: "登录", exact: true }).click();
}

/** 使用隔离普通账号登录共享工作台。 */
export async function loginAsMember(page: Page) {
  const { email, password } = credentials();
  await page.goto("/login");
  await submitLogin(page, email, password);
  await expect(page).toHaveURL("/operators");
  await expect(
    page.getByRole("heading", { name: "算子广场", exact: true }),
  ).toBeVisible();
}
