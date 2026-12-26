/** 通过真实工作台验证草稿和画布操作，外部服务用明确的夹具模拟。 */
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import type { Operator } from "../src/adapters/operators/catalog";
import type { Graph } from "../src/adapters/workflows/drafts";
import { loginAsMember } from "./login";

/** 模拟一个目录样本，浏览器测试不访问真实存储服务。 */
const episode = {
  episode_index: 1,
  length: 2,
  fps: 10,
  cameras: [{ camera_key: "cam", from_seconds: 0.1, to_seconds: 0.3 }],
};
const sampleID = "sample_" + "a".repeat(64);

/** 构造只从算子广场返回的测试版本，不调用真实算子。 */
function galleryOperator(index: number): Operator {
  return {
    operator_id: "test.gallery_" + index,
    version: "2",
    name: "广场测试算子 " + index,
    description: "用于验证从广场添加节点",
    source: "PLATFORM",
    availability: "AVAILABLE",
    category: "处理",
    inputs: {
      input: {
        data_type: "pi.lerobot.dataset@1",
        unit: "DATASET",
        fields: ["dataset_id", "snapshot_id", "format", "episode_count"],
        required: true,
      },
    },
    outputs: {
      output: {
        data_type: "pi.lerobot.dataset@1",
        unit: "DATASET",
        fields: ["dataset_id", "snapshot_id", "format", "episode_count"],
        required: true,
      },
    },
    parameters_schema: {
      properties: {
        mode: {
          type: "string",
          title: "处理模式",
          default: "standard",
        },
      },
    },
  };
}

/** 通过真实表单创建独立工作流，避免用例共享草稿。 */
async function createWorkflow(
  page: Page,
  name = "画布回归 " + crypto.randomUUID(),
) {
  await page.goto("/workflows");
  await page.getByRole("button", { name: "新建工作流" }).click();
  const dialog = page.getByRole("dialog", { name: "新建工作流" });
  const nameField = dialog.getByLabel("工作流名称");
  await expect(nameField).toBeFocused();
  await expect(dialog.getByRole("combobox")).toHaveCount(0);
  await nameField.fill(name);
  await page.getByRole("button", { name: "创建草稿" }).click();
  await expect(page).toHaveURL(/\/workflows\/[^/]+$/);
}

/** 在 React Flow 画布上从指定输出端口拖到目标输入端口。 */
async function connect(
  page: Page,
  from: string,
  to: string,
  output = "output",
  input = "input",
) {
  const source = page.locator(
    `.react-flow__node[data-id="${from}"] .react-flow__handle.source[data-handleid="${output}"]`,
  );
  const target = page.locator(
    `.react-flow__node[data-id="${to}"] .react-flow__handle.target[data-handleid="${input}"]`,
  );
  await expect(source).toBeVisible();
  await expect(target).toBeVisible();
  await target.hover();
  await source.hover();
  const start = await source.boundingBox();
  const end = await target.boundingBox();
  if (!start || !end) {
    throw new Error("未找到要连接的画布端口");
  }
  await page.mouse.move(start.x + start.width / 2, start.y + start.height / 2);
  await page.mouse.down();
  await page.mouse.move(end.x + end.width / 2, end.y + end.height / 2, {
    steps: 20,
  });
  await page.mouse.up();
}

/** 从节点菜单选择数据集或公开算子，打开时焦点落在搜索框。 */
async function addNode(page: Page, name: RegExp) {
  await page.getByRole("button", { name: "添加节点" }).click();
  const dialog = page.getByRole("dialog", { name: "添加节点" });
  await expect(dialog.getByRole("textbox", { name: "搜索算子" })).toBeFocused();
  await dialog.getByRole("button", { name }).click();
  await expect(dialog).toBeHidden();
}

test.beforeEach(({ page }) => loginAsMember(page));

/** 广场没有登记版本时，画布目录中的诊断和交付节点不能从菜单添加。 */
test("广场为空时只能添加数据集输入", async ({ page }) => {
  await page.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items: [] } }),
  );
  await createWorkflow(page);
  const nodes = page.locator(".canvas-node");
  await expect(nodes).toHaveCount(0);
  await page.getByRole("button", { name: "添加节点" }).click();
  const menu = page.getByRole("dialog", { name: "添加节点" });
  const rows = menu.locator(".node-palette-option");
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText("数据集输入");
  await expect(menu.getByRole("group", { name: "数据集节点" })).toBeVisible();
  await expect(menu.getByRole("group", { name: "算子广场" })).toHaveCount(0);
  await menu.getByRole("textbox").fill("自动验收");
  await expect(menu.getByText("没有匹配的节点。")).toBeVisible();
  await menu.getByRole("textbox").clear();
  await rows.first().click();
  await expect(nodes).toHaveCount(1);
  await expect(nodes.first()).toContainText("数据集输入");
});

/** 当前目录可以添加未开放执行的版本，退役节点只显示为不可用。 */
test("新增菜单显示当前算子，退役节点不可解析", async ({ page }) => {
  const current = {
    ...galleryOperator(1),
    availability: "UNAVAILABLE",
  } satisfies Operator;
  await page.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items: [current] } }),
  );
  await createWorkflow(page);
  await page.getByRole("button", { name: "添加节点" }).click();
  const menu = page.getByRole("dialog", { name: "添加节点" });
  await expect(menu.getByText(current.name)).toBeVisible();
  await expect(menu.getByText("未开放执行")).toBeVisible();
  await expect(
    menu.getByRole("button", { name: new RegExp(current.name) }),
  ).toBeEnabled();
  await menu.getByRole("button", { name: "关闭算子库" }).click();
  const path = new URL(page.url()).pathname;
  await page.route("**/internal" + path, (route) =>
    route.fulfill({
      json: {
        workflow_id: path.split("/").at(-1),
        name: "退役节点草稿",
        revision: 2,
        latest_version: 0,
        graph: {
          nodes: [
            {
              id: "legacy",
              operator_id: "pi.dataset_read",
              version: "1",
            },
          ],
          edges: [],
        },
      },
    }),
  );
  await page.reload();
  const node = page.locator(".canvas-node");
  await expect(node).toContainText("算子版本不可用");
  await expect(node.locator(".react-flow__handle")).toHaveCount(0);
  await page.getByRole("button", { name: "添加节点" }).click();
  const reader = page
    .getByRole("dialog", { name: "添加节点" })
    .getByRole("button", { name: /数据集输入/ });
  await expect(reader).toHaveCount(1);
  await expect(reader).toContainText("v2");
});

/** 短窗口和窄屏下，算子内容不得越过行边界，滚动时搜索框保持可见。 */
test("添加节点菜单按列对齐且只滚动结果", async ({ page }) => {
  const items = Array.from({ length: 12 }, (_, index) =>
    galleryOperator(index),
  );
  await page.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items } }),
  );
  await createWorkflow(page);
  await page.getByRole("button", { name: "添加节点" }).click();
  const menu = page.getByRole("dialog", { name: "添加节点" });
  const search = menu.getByRole("textbox");
  const rows = menu.locator(".node-palette-option");
  await expect(rows).toHaveCount(items.length + 1);
  await expect(rows.first()).toContainText("数据集输入");
  await expect(rows.last()).toContainText(items[items.length - 1].name);
  for (const viewport of [
    { width: 903, height: 515 },
    { width: 375, height: 667 },
  ]) {
    await page.setViewportSize(viewport);
    await expect(menu).toBeInViewport({ ratio: 1 });
    const fits = await rows.evaluateAll((buttons) => {
      const first = buttons[0].querySelector("svg")?.getBoundingClientRect();
      return buttons.every((button) => {
        const plus = button.querySelector("svg")?.getBoundingClientRect();
        return (
          button.scrollWidth <= button.clientWidth &&
          button.scrollHeight <= button.clientHeight &&
          plus?.left === first?.left
        );
      });
    });
    expect(fits).toBe(true);
    await rows.last().scrollIntoViewIfNeeded();
    await expect(search).toBeInViewport({ ratio: 1 });
  }
  await search.fill("数据集输入");
  await expect(rows).toHaveCount(1);
  await rows.first().click();
  await expect(menu).toBeHidden();
});

/** 验证同名工作流独立管理，并在删除失败后可以重试。 */
test("配置工作流、取消删除和重试删除", async ({ page }) => {
  const original = "同名工作流 " + crypto.randomUUID();
  const renamed = original + " 修改后";
  await createWorkflow(page, original);
  const path = new URL(page.url()).pathname;
  await createWorkflow(page, original);
  await page.goto("/workflows");

  const row = page
    .getByRole("row")
    .filter({ has: page.locator('a[href="' + path + '"]') });
  const configure = row.getByRole("button", { name: "配置", exact: true });
  await configure.click();
  const settings = page.getByRole("dialog", { name: "配置工作流" });
  const nameField = settings.getByLabel("工作流名称");
  await expect(nameField).toBeFocused();
  await expect(nameField).toHaveValue(original);
  await expect(
    settings.getByRole("link", { name: "进入画布" }),
  ).toHaveAttribute("href", path);
  await nameField.fill(renamed);
  await settings.getByRole("button", { name: "保存配置" }).click();
  await expect(settings).toBeHidden();
  await expect(
    row.getByRole("link", { name: renamed, exact: true }),
  ).toBeVisible();
  const untouched = page.getByRole("link", { name: original, exact: true });
  await expect(untouched).toHaveCount(1);

  const remove = row.getByRole("button", { name: "删除", exact: true });
  const confirmation = page.getByRole("dialog", { name: "删除工作流" });
  await remove.click();
  const cancel = confirmation.getByRole("button", {
    name: "取消",
    exact: true,
  });
  await expect(confirmation).toContainText(renamed);
  await expect(cancel).toBeFocused();
  await cancel.click();
  await expect(row).toBeVisible();
  await expect(remove).toBeFocused();

  await page.route(
    "**/internal" + path,
    async (route) => {
      await route.fulfill({ status: 503, json: { message: "模拟删除失败" } });
    },
    { times: 1 },
  );
  await remove.click();
  const confirm = confirmation.getByRole("button", { name: "确认删除" });
  await confirm.click();
  await expect(confirmation.getByRole("alert")).toHaveText("模拟删除失败");
  await confirm.click();
  await expect(confirmation).toBeHidden();
  await expect(row).toHaveCount(0);
  await expect(page.getByRole("button", { name: "新建工作流" })).toBeFocused();
  await page.reload();
  await expect(untouched).toBeVisible();
  await expect(row).toHaveCount(0);
});

/** 当前数据集算子链可从草稿解析，编辑参数后可保存为不可变版本。 */
test("从已有数据集算子草稿保存版本", async ({ page }) => {
  const operators = [galleryOperator(20), galleryOperator(21)];
  await page.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items: operators } }),
  );
  await createWorkflow(page);
  await mockWorkflowStorage(page, new URL(page.url()).pathname);
  const steps = [
    "pi.dataset_read",
    ...operators.map((item) => item.operator_id),
  ];
  await seedDraft(page, {
    nodes: steps.map((operator_id, index) => ({
      id: "step_" + index,
      operator_id,
      version: "2",
    })),
    edges: steps.slice(1).map((_, index) => ({
      from: "step_" + index + ".output",
      to: "step_" + (index + 1) + ".input",
    })),
  });
  await expect(page.locator(".react-flow__edge")).toHaveCount(2);
  await page.getByRole("button", { name: "适应视图" }).click();
  await page
    .locator(".canvas-node")
    .filter({ hasText: operators[0].name })
    .click();
  await page.getByLabel("处理模式").fill("strict");
  await page.getByRole("button", { name: "保存版本" }).click();
  await expect(page.locator(".editor-header .pill")).toHaveText("v1");
});

/** 用内存应答保存只存在于测试目录的广场算子图。 */
async function mockWorkflowStorage(
  target: Page | BrowserContext,
  path: string,
) {
  let revision = 1;
  let latestVersion = 0;
  let graph: Graph = { nodes: [], edges: [] };
  const workflowID = path.split("/").at(-1);
  await target.route("**/internal" + path, async (route) => {
    if (route.request().method() !== "GET") {
      await route.fallback();
      return;
    }
    await route.fulfill({
      json: {
        workflow_id: workflowID,
        name: "数据集算子画布",
        revision,
        latest_version: latestVersion,
        graph,
      },
    });
  });
  await target.route("**/internal" + path + "/draft", async (route) => {
    const body = route.request().postDataJSON() as {
      revision: number;
      graph: Graph;
    };
    if (body.revision !== revision) {
      await route.fulfill({
        status: 409,
        json: { message: "草稿修订冲突" },
      });
      return;
    }
    revision++;
    graph = body.graph;
    await route.fulfill({
      json: {
        workflow_id: workflowID,
        name: "数据集算子画布",
        revision,
        latest_version: latestVersion,
        graph,
      },
    });
  });
  await target.route("**/internal" + path + "/versions", async (route) => {
    latestVersion = 1;
    await route.fulfill({
      status: 201,
      json: { workflow_id: workflowID, version: 1, graph },
    });
  });
}

/** 用真实草稿接口放置已有节点，覆盖解析和编辑不在选择器里的内置步骤。 */
async function seedDraft(page: Page, graph: Graph) {
  const path = new URL(page.url()).pathname;
  const status = await page.evaluate(
    async ({ path, graph }) => {
      const response = await fetch("/internal" + path + "/draft", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          "Idempotency-Key": crypto.randomUUID(),
        },
        body: JSON.stringify({ revision: 1, graph }),
      });
      return response.status;
    },
    { path, graph },
  );
  expect(status).toBeGreaterThanOrEqual(200);
  expect(status).toBeLessThan(300);
  await page.reload();
}

/** 保存数据集算子连线和参数，重新加载后仍能打开相同版本。 */
test("新建、连线、保存版本并重载画布", async ({ page }) => {
  const operators = [
    galleryOperator(30),
    galleryOperator(31),
    galleryOperator(32),
  ];
  await page.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items: operators } }),
  );
  await createWorkflow(page);
  await mockWorkflowStorage(page, new URL(page.url()).pathname);
  await seedDraft(page, {
    nodes: [
      { id: "read", operator_id: "pi.dataset_read", version: "2" },
      ...operators.map((item, index) => ({
        id: "operator_" + index,
        operator_id: item.operator_id,
        version: item.version,
      })),
    ],
    edges: [],
  });
  await expect(page.locator(".editor-header [role=status]")).toContainText(
    "草稿已保存",
  );
  await page.getByRole("button", { name: "适应视图" }).click();
  const nodeIDs = await page
    .locator(".react-flow__node")
    .evaluateAll((nodes) => nodes.map((node) => node.getAttribute("data-id")!));
  await connect(page, nodeIDs[0], nodeIDs[1]);
  await expect(page.locator(".react-flow__edge")).toHaveCount(1);
  await connect(page, nodeIDs[1], nodeIDs[2]);
  await expect(page.locator(".react-flow__edge")).toHaveCount(2);
  await connect(page, nodeIDs[2], nodeIDs[3]);
  await expect(page.locator(".react-flow__edge")).toHaveCount(3);
  await page
    .locator(".canvas-node")
    .filter({ hasText: operators[0].name })
    .click();
  await page.getByLabel("处理模式").fill("strict");
  await page.getByRole("button", { name: "保存版本" }).click();
  await expect(page.locator(".editor-header .pill")).toHaveText("v1");
  await page.reload();
  await expect(page.locator(".react-flow__edge")).toHaveCount(3);
  await expect(page.locator(".editor-header .pill")).toHaveText("v1");
});

/** 验证右键和拖线菜单、原子撤销，以及视口操作不写业务草稿。 */
test("按端口添加下游节点并整理画布", async ({ page }) => {
  const operator = galleryOperator(0);
  await page.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items: [operator] } }),
  );
  await createWorkflow(page);
  const path = new URL(page.url()).pathname;
  // 模拟广场版本的草稿写入，避免在共享测试目录登记专用算子。
  await page.route("**/internal" + path + "/draft", (route) => {
    const { graph, revision } = route.request().postDataJSON();
    return route.fulfill({
      json: {
        workflow_id: path.split("/").at(-1),
        name: "下游节点测试",
        revision: revision + 1,
        latest_version: 0,
        graph,
      },
    });
  });
  const add = page.getByRole("button", { name: "添加节点", exact: true });
  const palette = page.getByRole("dialog", { name: "添加节点", exact: true });
  await add.click();
  await expect(palette.getByRole("textbox")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(add).toBeFocused();
  await add.click();
  await palette.getByRole("button", { name: "关闭算子库" }).click();
  await expect(add).toBeFocused();

  const pane = page.locator(".react-flow__pane");
  await pane.click({ button: "right", position: { x: 180, y: 140 } });
  await expect(palette.locator(".node-palette-option")).toHaveCount(2);
  await expect(palette.getByRole("group", { name: "算子广场" })).toContainText(
    operator.name,
  );
  await palette.getByRole("button", { name: /数据集输入/ }).click();
  const reader = page
    .locator(".react-flow__node")
    .filter({ hasText: "数据集输入" });
  const range = page
    .locator(".react-flow__node")
    .filter({ hasText: operator.name });
  const source = reader.locator(".react-flow__handle.source");
  await source.hover();
  const start = await source.boundingBox();
  if (!start) throw new Error("数据集输入未显示输出端口");
  await page.mouse.move(start.x + start.width / 2, start.y + start.height / 2);
  await page.mouse.down();
  await page.mouse.move(start.x + 170, start.y + 110, { steps: 20 });
  await page.mouse.up();
  const downstream = page.getByRole("dialog", { name: "添加下游节点" });
  await expect(downstream.locator(".node-palette-option")).toHaveCount(1);
  await expect(
    downstream.getByRole("group", { name: "数据集节点" }),
  ).toHaveCount(0);
  await downstream
    .getByRole("button", { name: /广场测试算子 0.*输入 input/ })
    .click();
  const edge = page.locator(".react-flow__edge");
  await expect(edge).toHaveCount(1);
  await page.getByRole("button", { name: "撤销", exact: true }).click();
  await expect(range).toHaveCount(0);
  await expect(edge).toHaveCount(0);
  await page.getByRole("button", { name: "重做", exact: true }).click();
  await expect(edge).toHaveCount(1);
  await expect(range).toBeVisible();

  const saved = page.locator(".editor-header [role=status]");
  await expect(saved).toContainText("草稿已保存");
  const revision = await saved.innerText();
  await range.click();
  const inspector = page.getByRole("region", { name: "节点属性" });
  await expect(inspector).toBeVisible();
  await page.getByRole("button", { name: "适应视图" }).click();
  await expect(inspector).toBeVisible();
  await page.getByLabel("视图工具").click();
  await page.getByRole("button", { name: "纵向布局" }).click();
  await expect
    .poll(async () => {
      const upstream = await reader.boundingBox();
      const child = await range.boundingBox();
      return !!upstream && !!child && child.y > upstream.y + upstream.height;
    })
    .toBe(true);
  await page.getByRole("button", { name: "横向布局" }).click();
  await expect
    .poll(async () => {
      const upstream = await reader.boundingBox();
      const child = await range.boundingBox();
      return !!upstream && !!child && child.x > upstream.x + upstream.width;
    })
    .toBe(true);
  await expect(inspector).toBeVisible();
  await page.getByRole("button", { name: "手形工具" }).click();
  const transform = page.locator(".react-flow__viewport");
  const before = await transform.getAttribute("style");
  await pane.hover({ position: { x: 60, y: 60 } });
  await page.mouse.down();
  await page.mouse.move(160, 180, { steps: 10 });
  await page.mouse.up();
  await expect(transform).not.toHaveAttribute("style", before!);
  await expect(saved).toHaveText(revision);
});

/** 模拟首个改名应答丢失，重新提交须沿用同一个幂等键。 */
test("画布改名失败后保留输入并重放请求", async ({ page }) => {
  await createWorkflow(page, "待改名画布");
  const endpoint = "**/internal" + new URL(page.url()).pathname;
  let requestKey: string | null = null;
  await page.route(endpoint, async (route) => {
    if (route.request().method() !== "PATCH") {
      await route.continue();
      return;
    }
    const key = await route.request().headerValue("idempotency-key");
    expect(key).toBeTruthy();
    if (requestKey === null) {
      requestKey = key;
      const response = await route.fetch();
      expect(response.ok()).toBe(true);
      await route.abort();
      return;
    }
    expect(key).toBe(requestKey);
    await route.continue();
  });
  await page.getByRole("button", { name: "待改名画布" }).click();
  const input = page.getByLabel("工作流名称");
  await input.fill("已改名画布");
  await input.press("Enter");
  await expect(
    page.locator(".canvas-title-form").getByRole("alert"),
  ).toBeVisible();
  await expect(input).toHaveValue("已改名画布");
  await input.press("Enter");
  await expect(page.getByRole("heading", { name: "已改名画布" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { name: "已改名画布" })).toBeVisible();
  await expect(page.locator(".editor-header [role=status]")).toHaveText(
    "草稿已保存 · 修订 1",
  );
});

/** 按草稿修订拒绝旧写入，读失败不清除用户输入。 */
test("并发保存冲突和重读失败均保留本地编辑", async ({ page, context }) => {
  const operator = galleryOperator(40);
  await context.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items: [operator] } }),
  );
  await createWorkflow(page);
  await mockWorkflowStorage(context, new URL(page.url()).pathname);
  await seedDraft(page, {
    nodes: [
      {
        id: "operator",
        operator_id: operator.operator_id,
        version: operator.version,
      },
    ],
    edges: [],
  });
  await expect(page.locator(".editor-header [role=status]")).toHaveText(
    "草稿已保存 · 修订 2",
  );
  const other = await context.newPage();
  await other.goto(page.url());
  await expect(other.locator(".editor-header [role=status]")).toHaveText(
    "草稿已保存 · 修订 2",
  );
  await page.locator(".canvas-node").click();
  await page.getByLabel("处理模式").fill("first");
  await expect(page.locator(".editor-header [role=status]")).toHaveText(
    "草稿已保存 · 修订 3",
  );
  await other.locator(".canvas-node").click();
  await other.getByLabel("处理模式").fill("second");
  await expect(other.locator(".editor-header [role=status]")).toContainText(
    "草稿修订冲突",
  );
  await expect(other.getByLabel("处理模式")).toHaveValue("second");
  await other.route("**/internal/workflows/*", async (route) => {
    await route.fulfill({ status: 503, json: { message: "模拟读取失败" } });
  });
  await other.getByRole("button", { name: "查看最新草稿" }).click();
  await other
    .getByRole("dialog", { name: "重新读取草稿" })
    .getByRole("button", { name: "重新读取" })
    .click();
  await expect(other.locator(".editor-alert")).toContainText("模拟读取失败");
  await expect(other.locator(".editor-header [role=status]")).toContainText(
    "草稿修订冲突",
  );
  await expect(other.getByLabel("处理模式")).toHaveValue("second");
});

/** 用显式模拟的助手协议验证面板续读，真实画布仍保存手动编辑。 */
test("关闭重开画布助手，续读候选并拒绝过期建议", async ({ page }) => {
  await createWorkflow(page);
  const endpoint = "**/internal" + new URL(page.url()).pathname + "/assistant";
  let sent = 0;
  let reads = 0;
  let resume = () => {};
  const paused = new Promise<void>((resolve) => {
    resume = resolve;
  });
  await page.route(endpoint + "/status", (route) =>
    route.fulfill({ json: { ready: true } }),
  );
  await page.route(endpoint + "/turns", async (route) => {
    sent++;
    expect(route.request().postDataJSON()).toMatchObject({
      text: "添加数据集输入节点",
      base_revision: 1,
    });
    await route.fulfill({
      status: 202,
      json: { turn_id: "turn_fixture", conversation_id: "chat_fixture" },
    });
  });
  await page.route(endpoint + "/turns/turn_fixture/events?*", async (route) => {
    reads++;
    const after = new URL(route.request().url()).searchParams.get("after");
    const headers = { "Content-Type": "text/event-stream" };
    if (after === "0") {
      await route.fulfill({
        headers,
        body: 'id: 1\ndata: {"kind":"message","text":"已找到可用算子"}\n\n',
      });
      return;
    }
    expect(after).toBe("1");
    await paused;
    await route.fulfill({
      headers,
      body: [
        'id: 2\ndata: {"kind":"preview","candidate_id":"first","base_revision":1,"text":"添加读取节点"}',
        'id: 3\ndata: {"kind":"preview","candidate_id":"second","base_revision":1,"text":"其他读取建议"}',
        'id: 4\ndata: {"kind":"done"}',
        "",
      ].join("\n\n"),
    });
  });
  await page.route(endpoint + "/candidates/first/apply", async (route) => {
    expect(route.request().postDataJSON()).toEqual({ expected_revision: 1 });
    // 用真实草稿接口提交等价图；真实候选事务由 Go 集成测试覆盖。
    const path = new URL(page.url()).pathname;
    const response = await page.request.put("/internal" + path + "/draft", {
      headers: {
        Origin: new URL(page.url()).origin,
        "Idempotency-Key": crypto.randomUUID(),
      },
      data: {
        revision: 1,
        graph: {
          nodes: [
            { id: "reading", operator_id: "pi.dataset_read", version: "2" },
          ],
          edges: [],
        },
      },
    });
    expect(response.ok()).toBeTruthy();
    await route.fulfill({ response });
  });

  const toggle = page.getByRole("button", { name: "画布助手", exact: true });
  const panel = page.getByRole("complementary", { name: "画布助手" });
  await toggle.click();
  await panel.getByLabel("助手消息").fill("添加数据集输入节点");
  await panel.getByRole("button", { name: "发送消息" }).click();
  await expect(panel.getByText("已找到可用算子")).toBeVisible();
  await panel.getByRole("button", { name: "关闭画布助手" }).click();
  await expect(panel).toBeHidden();
  try {
    await toggle.click();
    await expect(panel.getByText("已找到可用算子")).toBeVisible();
    await expect.poll(() => reads).toBe(2);
  } finally {
    resume();
  }
  await expect(panel.getByText("添加读取节点", { exact: true })).toBeVisible();
  await expect(page.locator(".react-flow__node")).toHaveCount(0);
  await panel.getByRole("button", { name: "应用建议" }).first().click();
  await expect(panel.getByText("已应用")).toBeVisible();
  await expect(panel.getByText("草稿已变化，请重新生成。")).toBeVisible();
  await expect(panel.getByRole("button", { name: "应用建议" })).toBeDisabled();
  await expect(page.locator(".react-flow__node")).toHaveCount(1);
  expect(sent).toBe(1);
  await page.reload();
  await expect(page.locator(".react-flow__node")).toHaveCount(1);
});

/** 模拟正式运行已受理但响应丢失，重试须沿用幂等键。 */
test("正式运行选择完整输入和目标并恢复状态查询", async ({ page }) => {
  const operator = galleryOperator(50);
  await page.route("**/internal/operators?limit=*", (route) =>
    route.fulfill({ json: { items: [operator] } }),
  );
  await createWorkflow(page);
  await mockWorkflowStorage(page, new URL(page.url()).pathname);
  await seedDraft(page, {
    nodes: [
      { id: "reading", operator_id: "pi.dataset_read", version: "2" },
      {
        id: "processing",
        operator_id: operator.operator_id,
        version: operator.version,
      },
    ],
    edges: [{ from: "reading.output", to: "processing.input" }],
  });
  await expect(
    page.getByText("草稿已保存 · 修订 2", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "保存版本" }).click();
  await expect(page.locator(".editor-header .pill")).toHaveText("v1");
  const path = "/internal" + new URL(page.url()).pathname;
  await page.route("**/internal/datasets?*", async (route) => {
    await route.fulfill({
      json: {
        items: [
          {
            dataset_id: "source_fixture",
            name: "真实录制",
            format: "LEROBOT_V3",
            source: "KODO",
          },
        ],
      },
    });
  });
  await page.route("**/internal/datasets/result-locations", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            connection_id: "result_fixture",
            bucket: "output",
            prefix: "results/",
          },
        ],
      },
    }),
  );
  let key: string | undefined;
  let submissions = 0;
  const accepted = {
    run_id: "run_fixture",
    workflow_version: 1,
    status: "QUEUED",
    steps: [{ node_id: "reading", status: "QUEUED" }],
  };
  await page.route("**" + path + "/runs", async (route) => {
    if (route.request().method() !== "POST") {
      await route.fallback();
      return;
    }
    submissions++;
    expect(route.request().postDataJSON()).toEqual({
      workflow_version: 1,
      dataset_id: "source_fixture",
      result_connection_id: "result_fixture",
      confirm_external: true,
    });
    const header = await route.request().headerValue("idempotency-key");
    expect(header).toBeTruthy();
    if (!key) {
      key = header!;
      await route.abort();
      return;
    }
    expect(header).toBe(key);
    await route.fulfill({ status: 202, json: accepted });
  });
  let polls = 0;
  await page.route("**" + path + "/runs/run_fixture", async (route) => {
    polls++;
    if (polls === 1) {
      await route.abort();
      return;
    }
    await route.fulfill({
      json: {
        ...accepted,
        status: "SUCCEEDED",
        snapshot_id: "snapshot_input",
        steps: [{ node_id: "reading", status: "SUCCEEDED" }],
        output: {
          dataset_id: "target_fixture",
          snapshot_id: "snapshot_output",
          format: "LEROBOT_V3",
          episode_count: 12,
        },
      },
    });
  });

  const toggle = page.getByRole("button", { name: "运行", exact: true });
  await toggle.click();
  const panel = page.getByRole("dialog", { name: "运行工作流" });
  await expect(panel.getByText(/处理全部 Episode/)).toBeVisible();
  await panel.getByLabel("输入数据集").selectOption("source_fixture");
  await expect(panel.getByLabel("结果保存区")).toHaveValue("result_fixture");
  await panel.getByRole("checkbox", { name: /确认运行完整输入/ }).check();
  await panel.getByRole("button", { name: "开始运行" }).click();
  await panel.getByRole("button", { name: "重试提交" }).click();
  await panel.getByRole("button", { name: "重新查询" }).click();
  await expect(panel.getByText("Episode：12")).toBeVisible();
  await expect(panel.getByText("快照：snapshot_output")).toBeVisible();
  await panel.getByText("节点状态", { exact: true }).click();
  await expect(panel.getByText("reading · 已完成")).toBeVisible();
  expect(submissions).toBe(2);
});

/** 运行历史在列表和画布中复用，所有历史操作都只能读取。 */
test("刷新后可查看正式运行记录且不会重发执行", async ({ page }) => {
  const name = "运行历史 " + crypto.randomUUID();
  await createWorkflow(page, name);
  const canvas = new URL(page.url()).pathname;
  const path = "/internal" + canvas;
  const run = {
    run_id: "run_history",
    workflow_version: 1,
    status: "SUCCEEDED",
    snapshot_id: "snapshot_source",
    steps: [{ node_id: "reading", status: "SUCCEEDED" }],
    output: {
      dataset_id: "target_history",
      snapshot_id: "snapshot_result",
      format: "LEROBOT_V3",
      episode_count: 3,
    },
  };
  const methods: string[] = [];
  await page.route("**" + path + "/runs**", async (route) => {
    methods.push(route.request().method());
    if (route.request().method() !== "GET") {
      await route.abort();
      return;
    }
    if (new URL(route.request().url()).pathname.endsWith("/runs")) {
      await route.fulfill({ json: { items: [run] } });
      return;
    }
    await route.fulfill({ json: run });
  });

  const openHistory = page.getByRole("button", { name: "运行记录" });
  await openHistory.click();
  const history = page.getByRole("dialog", { name: "运行记录" });
  const detail = history.getByRole("region", { name: "运行详情" });
  await history.getByRole("button", { name: /v1 · 已完成/ }).click();
  await expect(detail.getByText("Episode：3")).toBeVisible();
  await history.getByRole("button", { name: "关闭弹窗" }).click();
  await page.reload();
  await openHistory.click();
  await history.getByRole("button", { name: /v1 · 已完成/ }).click();
  await expect(detail.getByText("target_history")).toBeVisible();
  await history.getByRole("button", { name: "关闭弹窗" }).click();

  await page.goto("/workflows");
  const row = page.getByRole("row").filter({ hasText: name });
  await row.getByRole("button", { name: "运行记录" }).click();
  await history.getByRole("button", { name: /v1 · 已完成/ }).click();
  await expect(detail.getByText("快照：snapshot_result")).toBeVisible();
  expect(methods.length).toBeGreaterThan(0);
  expect(methods.every((method) => method === "GET")).toBeTruthy();
});
