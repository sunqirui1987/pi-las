/** 通过独立控制台验证画布编辑和草稿恢复。 */
import { expect, test, type Page } from "@playwright/test";
import { loginAsMember } from "./login";

/** 从工作台进入真实的新建编排页。 */
async function openCanvas(page: Page) {
  await loginAsMember(page);
  await page.goto("/workflows/new");
  await expect(page.getByRole("textbox", { name: "工作流名称" })).toBeVisible();
}

/** 默认不让编辑区被工作台侧栏或参数表单占据。 */
test("全屏画布可添加节点、拖线、撤销并恢复已保存的草稿", async ({ page }) => {
  await openCanvas(page);
  const studio = page.locator("main.studio");
  const canvas = studio.getByLabel("工作流画布", { exact: true });
  const dock = canvas.getByRole("group", { name: "画布工具栏" });
  const palette = canvas.getByRole("region", { name: "添加节点菜单" });
  const inspector = canvas.getByRole("complementary", { name: "节点属性" });
  const title = studio.getByRole("textbox", { name: "工作流名称" });
  const name = "Canvas 回归 " + Date.now();
  await expect(studio).toHaveCSS("background-color", "rgb(11, 11, 11)");
  expect(await studio.boundingBox()).toEqual({
    x: 0,
    y: 0,
    ...page.viewportSize(),
  });
  await expect(canvas.getByRole("link", { name: "工作节点库" })).toBeVisible();
  const miniMap = canvas.getByRole("img", { name: "工作流缩略图" });
  await expect(miniMap).toBeVisible();
  await expect(studio.getByRole("button", { name: "运行全部" })).toBeDisabled();
  await expect(inspector).toHaveCount(0);
  await title.fill(name);

  await dock.getByRole("button", { name: "添加节点" }).click();
  await palette.getByRole("button", { name: "输入与输出" }).click();
  await expect(
    palette.getByRole("button", { name: "输入数据集" }),
  ).toBeVisible();
  await expect(miniMap.locator(".react-flow__minimap-node")).toHaveCount(2);
  if (process.env.PILAS_CANVAS_SCREENSHOT) {
    await page.screenshot({ path: process.env.PILAS_CANVAS_SCREENSHOT });
  }
  await palette.getByRole("button", { name: "输出数据集" }).click();
  await expect(
    inspector.getByRole("heading", { name: "输出数据集" }),
  ).toBeVisible();
  await inspector.getByRole("button", { name: "关闭节点属性" }).click();
  await dock.getByRole("button", { name: "适应画布" }).click();

  await dock.getByRole("button", { name: "添加节点" }).click();
  await palette.getByRole("button", { name: "工作节点", exact: true }).click();
  await palette.getByRole("textbox", { name: "搜索工作节点" }).fill("hello");
  await palette.getByRole("button", { name: /Hello World/ }).click();
  const work = canvas
    .locator(".studio-node-card")
    .filter({ hasText: "Hello World" });
  await expect(work).toBeVisible();
  await expect(miniMap.locator(".react-flow__minimap-node")).toHaveCount(3);
  await dock.getByRole("button", { name: "撤销" }).click();
  await expect(work).toHaveCount(0);
  await dock.getByRole("button", { name: "重做" }).click();
  await expect(work).toBeVisible();

  await canvas
    .locator('[data-kind="input"] .source')
    .dragTo(work.locator(".target"));
  const edges = canvas.locator(".react-flow__edge");
  await expect(edges).toHaveCount(1);
  await dock.getByRole("button", { name: "端口连线" }).click();
  const ports = canvas.getByRole("region", { name: "端口连线" });
  await ports
    .getByRole("combobox", { name: "从", exact: true })
    .selectOption({ label: "Hello World" });
  await ports.getByRole("button", { name: "连接", exact: true }).click();
  await expect(edges).toHaveCount(2);
  await ports.getByRole("button", { name: "连接", exact: true }).click();
  await expect(canvas.getByRole("alert")).toContainText("已有连线");
  await ports.getByRole("button", { name: "关闭端口面板" }).click();
  await work.click();
  await page.keyboard.press("Delete");
  await expect(work).toHaveCount(0);
  await expect(edges).toHaveCount(0);
  await dock.getByRole("button", { name: "撤销" }).click();
  await expect(work).toBeVisible();
  await expect(edges).toHaveCount(2);

  await studio.getByRole("button", { name: "保存草稿" }).click();
  await expect(page).toHaveURL(/\/workflows\/(?!new)[^/?]+$/);
  await page.reload();
  await expect(title).toHaveValue(name);
  await expect(work).toBeVisible();
  await expect(edges).toHaveCount(2);
  await studio.getByRole("button", { name: "运行选项" }).click();
  await studio.getByRole("link", { name: "运行记录" }).click();
  await expect(
    page.getByRole("heading", { name: name + " · 运行记录" }),
  ).toBeVisible();
});

/** 窄屏工具栏和两级菜单都能在视口内使用。 */
test("窄屏仍能打开输入与输出菜单", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 700 });
  await openCanvas(page);
  await page.getByRole("button", { name: "添加节点", exact: true }).click();
  await page.getByRole("button", { name: "输入与输出" }).click();
  const output = page.getByRole("button", { name: "输出数据集" });
  await expect(output).toBeInViewport({ ratio: 1 });
  await output.press("Escape");
  await expect(
    page.getByRole("button", { name: "添加节点", exact: true }),
  ).toBeFocused();
  expect(await page.locator("body").evaluate((body) => body.scrollWidth)).toBe(
    360,
  );
});
