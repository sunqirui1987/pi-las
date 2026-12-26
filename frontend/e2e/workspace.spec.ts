import { expect, test } from "@playwright/test";
import { loginAsMember } from "./login";

/** 在窄屏验证共享工作台以及业务表格的滚动边界。 */
test("窄屏工作流表格在容器内滚动，普通账号看不到管理入口", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await loginAsMember(page);
  const navigation = page.getByRole("navigation", { name: "工作台" });
  await expect(
    page.getByRole("link", { name: "平台管理", exact: true }),
  ).toHaveCount(0);
  await page.getByRole("button", { name: "新建工作流" }).click();
  await page
    .getByLabel("工作流名称")
    .fill("窄屏工作流".repeat(9) + crypto.randomUUID().slice(0, 8));
  await page.getByRole("button", { name: "创建草稿" }).click();
  await expect(page).toHaveURL(/\/workflows\/[^/]+$/);
  await page.goto("/workflows");
  await expect(
    navigation.getByRole("link", { name: "工作流" }),
  ).toHaveAttribute("aria-current", "page");
  const table = page.getByRole("table", { name: "工作流列表" });
  await expect(table).toBeVisible();
  const scroll = page.locator(".table-scroll").filter({ has: table });
  expect(
    await scroll.evaluate(
      (element) => element.scrollWidth > element.clientWidth,
    ),
  ).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
});

/** 用空目录和失败响应分别验证空态、重试与筛选重置。 */
test("算子目录失败可重试，搜索为空可清空条件", async ({ page }) => {
  await loginAsMember(page);
  const catalog = "**/internal/operators?limit=*";
  await page.route(catalog, (route) =>
    route.fulfill({ status: 503, json: { message: "模拟读取失败" } }),
  );
  await page.getByRole("link", { name: "算子广场" }).click();
  await expect(
    page.getByRole("alert").filter({ hasText: "模拟读取失败" }),
  ).toBeVisible();
  await page.unroute(catalog);
  await page.route(catalog, (route) => route.fulfill({ json: { items: [] } }));
  await page.getByRole("button", { name: "重试" }).click();
  const search = page.getByRole("searchbox", { name: "搜索算子" });
  await expect(page.getByText("暂无登记算子")).toBeVisible();
  await search.fill(crypto.randomUUID());
  await expect(page.getByText("没有匹配的算子")).toBeVisible();
  await page.getByRole("button", { name: "清空条件" }).click();
  await expect(search).toHaveValue("");
  await expect(page.getByText("暂无登记算子")).toBeVisible();
});

/** 工作台只提供共享目录，不保留个人发布页面及接口。 */
test("成员只使用平台共享算子目录", async ({ page }) => {
  await loginAsMember(page);
  await page.getByRole("link", { name: "算子广场" }).click();
  await expect(page.getByRole("heading", { name: "全部算子" })).toBeVisible();
  await expect(page.getByRole("list", { name: "推荐算子" })).toHaveCount(0);
  expect(
    (
      await page.request.get("/internal/operators/pi.dataset_read/versions/2")
    ).status(),
  ).toBe(404);
  await expect(page.getByRole("link", { name: "创建个人算子" })).toHaveCount(0);
  expect(
    (await page.request.get("/internal/operators/semantic-options")).status(),
  ).toBe(404);
  expect((await page.goto("/operators/new"))?.status()).toBe(404);
});
