import { expect, test, type Page } from "@playwright/test";
import type {
  DatasetPreview,
  DirectoryImport,
} from "../src/adapters/datasets/datasets";
import { loginAsMember } from "./login";

test.beforeEach(({ page }) => loginAsMember(page));

const datasetPath = "**/internal/datasets";
const root = { connection_id: "test-kodo", bucket: "samples", prefix: "lab/" };
const preview: DatasetPreview = {
  page: 1,
  page_size: 20,
  total: 1,
  samples: [
    {
      sample_id: "sample-1",
      input_revision: "revision-1",
      episode: {
        episode_index: 0,
        length: 12,
        fps: 10,
        cameras: [{ camera_key: "cam_high", from_seconds: 0, to_seconds: 1.2 }],
      },
    },
  ],
  issues: [],
  empty: false,
};

/** 模拟控制台授权，浏览器用例不需要七牛凭证。 */
async function openImport(page: Page, target = false) {
  await page.route(datasetPath + "/locations", (route) =>
    route.fulfill({ json: { items: [root] } }),
  );
  await page.route(datasetPath + "/formats", (route) =>
    route.fulfill({
      json: { items: [{ value: "LEROBOT_V3", label: "LeRobot V3" }] },
    }),
  );
  await page.goto("/datasets");
  if (target)
    await page.getByRole("button", { name: "保存目标", exact: true }).click();
  const title = target ? "创建保存目标" : "登记录制";
  const launcher = page.getByRole("button", {
    name: title,
    exact: true,
  });
  await expect(launcher).toHaveCount(1);
  await launcher.click();
  return { launcher, dialog: page.getByRole("dialog", { name: title }) };
}

/** 详情夹具区分来源，并模拟独立读取 Episode。 */
async function routeDetail(page: Page, id: string, input: DirectoryImport) {
  const path = datasetPath + "/" + id;
  await page.route(path, (route) =>
    route.fulfill({
      json: {
        ...input,
        format: "LEROBOT_V3",
        dataset_id: id,
        episodes: 1,
        source: "KODO",
      },
    }),
  );
  await page.route(path + "/preview?**", (route) =>
    route.fulfill({ json: preview }),
  );
}

/** 服务端校验失败时保留文本和重试回执键。 */
test("已有存储目录从同一入口新增，失败后可重试", async ({ page }) => {
  const id = "ds-browser-fixture";
  const expected: DirectoryImport = {
    format: "LEROBOT_V3",
    input_revision: "checked-revision",
    name: "测试数据包",
    location: { ...root, prefix: "lab/recordings/pick/" },
  };
  const attempts: { key: string | undefined; body: unknown }[] = [];
  await page.route(datasetPath, async (route) => {
    const request = route.request();
    if (request.method() === "GET")
      return route.fulfill({ json: { items: [] } });
    attempts.push({
      key: request.headers()["idempotency-key"],
      body: request.postDataJSON(),
    });
    if (attempts.length === 1)
      return route.fulfill({
        status: 503,
        json: { message: "目录暂时不可读" },
      });
    return route.fulfill({ status: 201, json: { dataset_id: id } });
  });
  await routeDetail(page, id, expected);
  await page.route(/[/]internal[/]datasets[/]directories[?]/, (route) => {
    const query = new URL(route.request().url()).searchParams;
    const prefix = query.get("prefix");
    const marker = query.get("marker");
    const result =
      prefix === "lab/" && !marker
        ? { prefixes: ["lab/other/"], marker: "next" }
        : prefix === "lab/"
          ? { prefixes: ["lab/recordings/"] }
          : prefix === "lab/recordings/"
            ? { prefixes: ["lab/recordings/pick/"] }
            : { prefixes: [] };
    return route.fulfill({ json: result });
  });
  let checks = 0;
  await page.route(datasetPath + "/directory-check", (route) => {
    expect(route.request().postDataJSON()).toEqual({
      location: expected.location,
      format: expected.format,
    });
    checks++;
    if (checks === 1) {
      return route.fulfill({
        status: 422,
        json: { message: "缺少任务表，请确认录制根目录" },
      });
    }
    return route.fulfill({
      json: {
        format: expected.format,
        cameras: 1,
        episodes: 1,
        input_revision: expected.input_revision,
      },
    });
  });
  const { dialog } = await openImport(page);
  await expect(dialog.locator('input[type="file"]')).toHaveCount(0);
  await expect(dialog.getByLabel("数据集格式")).toHaveValue("LEROBOT_V3");
  await expect(dialog.getByLabel("录制来源")).toContainText("samples / lab/");
  await expect(dialog.getByRole("button", { name: "登记录制" })).toBeDisabled();
  const submit = dialog.getByRole("button", { name: "登记录制" });
  await dialog.getByRole("button", { name: "浏览目录" }).click();
  await dialog.getByRole("button", { name: "加载更多目录" }).click();
  await dialog.getByRole("button", { name: "recordings" }).click();
  await dialog.getByRole("button", { name: "pick" }).click();
  await expect(
    dialog.getByRole("navigation", { name: "目录层级" }),
  ).toContainText("pick");
  await dialog.getByRole("button", { name: "使用此目录" }).click();
  await expect(dialog.getByRole("alert")).toContainText("缺少任务表");
  await expect(submit).toBeDisabled();
  await dialog.getByRole("button", { name: "重新校验" }).click();
  await expect(
    dialog.getByText("校验通过 · LeRobot V3 · 1 条 Episode · 1 个相机"),
  ).toBeVisible();
  await expect(dialog.getByLabel("数据集名称")).toHaveValue("pick");
  await dialog.getByLabel("数据集名称").fill(expected.name);
  await submit.click();
  await expect(dialog.getByRole("alert")).toContainText("目录暂时不可读");
  await expect(
    dialog.getByText("samples / lab/recordings/pick/", { exact: true }),
  ).toBeVisible();
  await expect(dialog.getByLabel("数据集名称")).toHaveValue(expected.name);
  await submit.click();
  await expect(page).toHaveURL("/datasets/" + id);
  await expect(
    page.getByRole("heading", { name: expected.name }),
  ).toBeVisible();
  await expect(
    page.getByRole("region", { name: "样本预览结果" }),
  ).toContainText("Episode 0");
  expect(attempts).toHaveLength(2);
  expect(attempts[0].key).toBeTruthy();
  expect(attempts[0].body).toEqual(expected);
  expect(attempts[1]).toEqual(attempts[0]);
});

/** 手填保留对象键，换目录时不会继续使用已经成功的旧预检。 */
test("手填相对目录，修改后须重新校验", async ({ page }) => {
  const checks: string[] = [];
  await page.route(datasetPath + "/directory-check", (route) => {
    const { location } = route.request().postDataJSON();
    checks.push(location.prefix);
    return route.fulfill({
      json: {
        format: "LEROBOT_V3",
        episodes: 2,
        cameras: 2,
        exceeds_run_limit: true,
        input_revision: "checked-" + checks.length,
      },
    });
  });
  const { dialog } = await openImport(page);
  await dialog.getByText("本地录制怎么上传？", { exact: true }).click();
  await expect(
    dialog.getByText("pi-las-input / input/project1/meta/info.json", {
      exact: true,
    }),
  ).toBeVisible();
  const directory = dialog.getByLabel("输入目录");
  const verify = dialog.getByRole("button", { name: "校验目录", exact: true });
  const submit = dialog.getByRole("button", { name: "登记录制", exact: true });
  for (const invalid of [
    "../Secret/",
    "/absolute/",
    "a//b",
    "https://example.test/test/",
    "a\\b",
  ]) {
    await directory.fill(invalid);
    await expect(directory).toHaveAttribute("aria-invalid", "true");
    await expect(verify).toBeDisabled();
  }
  await directory.fill("Project%201");
  await expect(
    dialog.getByText("完整位置：samples / lab/Project%201/", { exact: true }),
  ).toBeVisible();
  await expect(submit).toBeDisabled();
  await verify.click();
  await expect(dialog.getByText(/2 条 Episode · 2 个相机/)).toBeVisible();
  await expect(dialog.getByText(/32 MiB/)).toBeVisible();
  await expect(submit).toBeEnabled();
  await directory.fill("other/");
  await expect(dialog.getByText(/校验通过/)).toHaveCount(0);
  await expect(submit).toBeDisabled();
  await verify.click();
  await expect(submit).toBeEnabled();
  expect(checks).toEqual(["lab/Project%201/", "lab/other/"]);
});

/** 不浏览目录也能创建；后来绑定同一条记录才读取 Episode。 */
test("先创建待绑定数据集，再从共享目录绑定同一条记录", async ({ page }) => {
  const id = "ds-browser-unbound";
  const name = "先创建的录制";
  const path = datasetPath + "/" + id;
  const location = { ...root, prefix: "lab/project1/" };
  const revision = "checked-project1";
  let bound = false;
  let browseRequests = 0;
  let previewRequests = 0;
  await page.route(datasetPath, (route) => {
    if (route.request().method() === "GET") {
      return route.fulfill({ json: { items: [] } });
    }
    expect(route.request().postDataJSON()).toEqual({
      name,
      format: "LEROBOT_V3",
    });
    return route.fulfill({ status: 201, json: { dataset_id: id } });
  });
  await page.route(path, (route) =>
    route.fulfill({
      json: {
        name,
        format: "LEROBOT_V3",
        dataset_id: id,
        ...(bound
          ? { source: "KODO", location, episodes: 1 }
          : { source: "UNBOUND" }),
      },
    }),
  );
  await page.route(path + "/preview?**", (route) => {
    previewRequests++;
    return route.fulfill({ json: preview });
  });
  await page.route(/[/]internal[/]datasets[/]directories[?]/, (route) => {
    browseRequests++;
    const prefix = new URL(route.request().url()).searchParams.get("prefix");
    return route.fulfill({
      json: { prefixes: prefix === root.prefix ? [location.prefix] : [] },
    });
  });
  await page.route(datasetPath + "/directory-check", (route) => {
    expect(route.request().postDataJSON()).toEqual({
      location,
      format: "LEROBOT_V3",
    });
    return route.fulfill({
      json: {
        format: "LEROBOT_V3",
        cameras: 1,
        episodes: 1,
        input_revision: revision,
      },
    });
  });
  await page.route(path + "/binding", (route) => {
    expect(route.request().postDataJSON()).toEqual({
      location,
      input_revision: revision,
    });
    expect(route.request().headers()["idempotency-key"]).toBeTruthy();
    bound = true;
    return route.fulfill({ json: { dataset_id: id } });
  });
  const { dialog } = await openImport(page);
  await dialog.getByLabel("数据集名称").fill(name);
  await dialog.getByLabel("暂不绑定目录").check();
  await dialog.getByRole("button", { name: "登记录制" }).click();
  await expect(page).toHaveURL("/datasets/" + id);
  await expect(page.getByText("待绑定", { exact: true })).toBeVisible();
  expect(browseRequests).toBe(0);
  expect(previewRequests).toBe(0);

  await page.getByRole("button", { name: "绑定目录" }).click();
  const binding = page.getByRole("dialog", { name: "绑定目录" });
  await binding.getByLabel("输入目录").fill("project1");
  await binding.getByRole("button", { name: "校验目录" }).click();
  await expect(
    binding.getByText("校验通过 · LeRobot V3 · 1 条 Episode · 1 个相机"),
  ).toBeVisible();
  await binding.getByRole("button", { name: "绑定目录" }).click();
  await expect(binding).toHaveCount(0);
  await expect(page).toHaveURL("/datasets/" + id);
  await expect(
    page.getByText("samples / lab/project1/", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("region", { name: "样本预览结果" }),
  ).toContainText("Episode 0");
});

/** 矮屏只滚动正文；切换来源不掉出弹窗，取消恢复入口键盘焦点。 */
test("小屏单列，底部操作可见，取消后焦点回到入口", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 440 });
  const { dialog, launcher } = await openImport(page);
  await expect(dialog.getByLabel("数据集名称")).toBeFocused();
  const name = await dialog.getByLabel("数据集名称").boundingBox();
  const format = await dialog.getByLabel("数据集格式").boundingBox();
  expect(name).not.toBeNull();
  expect(format).not.toBeNull();
  expect(format!.y).toBeGreaterThan(name!.y);
  const cancel = dialog.getByRole("button", { name: "取消" });
  await expect(cancel).toBeInViewport();
  await cancel.click();
  await expect(dialog).toHaveCount(0);
  await expect(launcher).toBeFocused();
});

/** 保存目标只提交获准结果区，无可预览样本，也不启动工作流。 */
test("在结果保存区创建待写入数据集", async ({ page }) => {
  const id = "ds-target";
  const target = {
    connection_id: "result-kodo",
    bucket: "output",
    prefix: "results/",
  };
  const input = {
    name: "清洗版",
    format: "LEROBOT_V3",
    connection_id: target.connection_id,
  };
  const item = {
    ...input,
    dataset_id: id,
    source: "TARGET",
    location: { ...target, prefix: target.prefix + id + "/" },
  };
  let previewRequests = 0;
  await page.route(datasetPath + "/result-locations", (route) =>
    route.fulfill({ json: { items: [target] } }),
  );
  await page.route(datasetPath + "/targets", (route) => {
    expect(route.request().postDataJSON()).toEqual(input);
    expect(route.request().headers()["idempotency-key"]).toBeTruthy();
    return route.fulfill({ status: 201, json: { dataset_id: id } });
  });
  await page.route(datasetPath + "/" + id, (route) =>
    route.fulfill({ json: item }),
  );
  await page.route(datasetPath + "/" + id + "/preview?**", (route) => {
    previewRequests++;
    return route.fulfill({ status: 409, json: { message: "待写入" } });
  });
  await page.route(/\/internal\/datasets\?q=/, (route) =>
    route.fulfill({ json: { items: [item] } }),
  );
  const { dialog } = await openImport(page, true);
  await expect(dialog.getByLabel("结果保存区")).toContainText(
    "output / results/",
  );
  await expect(dialog.getByRole("button", { name: "浏览目录" })).toHaveCount(0);
  await dialog.getByLabel("数据集名称").fill(input.name);
  await dialog.getByRole("button", { name: "创建保存目标" }).click();
  await expect(page).toHaveURL("/datasets/" + id);
  await expect(page.getByText("待写入", { exact: true })).toBeVisible();
  await expect(page.getByText(/不能预览或用作工作流输入/)).toBeVisible();
  expect(previewRequests).toBe(0);
  await page.getByRole("link", { name: "返回数据集" }).click();
  await expect(page.getByRole("row", { name: /清洗版/ })).toHaveCount(0);
  await page.getByRole("button", { name: "保存目标", exact: true }).click();
  await expect(page.getByRole("row", { name: /清洗版/ })).toContainText(
    "LeRobot V3",
  );
  await expect(page.getByRole("row", { name: /清洗版/ })).toContainText(
    "待写入",
  );
});

/** 列表使用真实网关和数据库保存登记，覆盖取消、刷新、筛选和删除。 */
test("编辑并删除待绑定数据集", async ({ page }) => {
  const name = "待绑定-" + Date.now();
  const newName = name + "-edited";
  const display = name + "-显示名";
  await page.goto("/datasets");
  await page.getByRole("button", { name: "登记录制" }).click();
  const create = page.getByRole("dialog", { name: "登记录制" });
  await create.getByLabel("数据集名称").fill(name);
  await create.getByLabel("暂不绑定目录").check();
  await create.getByRole("button", { name: "登记录制" }).click();
  await expect(page).toHaveURL(/\/datasets\/ds_/);
  const detailPath = page.url();
  await page.getByRole("link", { name: "返回数据集" }).click();
  const row = page.getByRole("row").filter({ hasText: name });
  await row.getByRole("button", { name: "编辑" }).click();
  const edit = page.getByRole("dialog", { name: "编辑数据集" });
  await expect(edit.getByLabel("数据集名称")).toBeFocused();
  await expect(edit.getByLabel("数据集名称")).toHaveValue(name);
  await edit.getByLabel("数据集名称").fill(newName);
  await edit.getByLabel("显示名称（可选）").fill(display);
  await edit.getByRole("button", { name: "保存修改" }).click();
  await expect(edit).toHaveCount(0);
  const search = page.getByRole("searchbox", { name: "搜索数据集" });
  await search.fill(newName);
  const editedRow = page.getByRole("row").filter({ hasText: display });
  await expect(editedRow).toContainText("待绑定");
  const remove = editedRow.getByRole("button", { name: "删除" });
  await remove.click();
  const confirmation = page.getByRole("dialog", { name: "删除数据集" });
  await expect(confirmation).toContainText("录制与结果文件会保留");
  await confirmation.getByRole("button", { name: "取消" }).click();
  await expect(remove).toBeFocused();
  await remove.click();
  await confirmation.getByRole("button", { name: "确认删除" }).click();
  await expect(confirmation).toHaveCount(0);
  await expect(page.getByText("没有匹配的数据集")).toBeVisible();
  await page.goto(detailPath);
  await expect(page.getByRole("main").getByRole("alert")).toContainText(
    "资源不存在",
  );
});

/** 编辑复用录制选择与预检；只有新路径的校验结果才能提交。 */
test("录制可换绑并刷新同一条登记的 Episode 数", async ({ page }) => {
  const original = { ...root, prefix: "lab/project1/" };
  const replacement = { ...root, prefix: "lab/project2/" };
  let item = {
    dataset_id: "ds-edit-recording",
    name: "Project one",
    format: "LEROBOT_V3",
    source: "KODO",
    episodes: 2,
    location: original,
  };
  await page.route(datasetPath + "?**", (route) =>
    route.fulfill({ json: { items: [item] } }),
  );
  await page.route(datasetPath + "/locations", (route) =>
    route.fulfill({ json: { items: [root] } }),
  );
  await page.route(datasetPath + "/directories?**", (route) => {
    const params = new URL(route.request().url()).searchParams;
    const prefixes =
      params.get("prefix") === root.prefix
        ? [original.prefix, replacement.prefix]
        : [];
    return route.fulfill({ json: { prefixes } });
  });
  await page.route(datasetPath + "/directory-check", (route) => {
    expect(route.request().postDataJSON()).toEqual({
      format: item.format,
      location: replacement,
    });
    return route.fulfill({
      json: {
        format: item.format,
        input_revision: "revised-recording",
        episodes: 3,
        cameras: 2,
      },
    });
  });
  let submitted: unknown;
  await page.route(datasetPath + "/" + item.dataset_id, (route) => {
    expect(route.request().method()).toBe("PATCH");
    expect(route.request().headers()["idempotency-key"]).toBeTruthy();
    submitted = route.request().postDataJSON();
    item = {
      ...item,
      name: "Rebound recording",
      location: replacement,
      episodes: 3,
    };
    return route.fulfill({ json: { dataset_id: item.dataset_id } });
  });
  await page.goto("/datasets");
  await page
    .getByRole("row", { name: /Project one/ })
    .getByRole("button", { name: "编辑" })
    .click();
  const dialog = page.getByRole("dialog", { name: "编辑数据集" });
  const path = dialog.getByLabel("输入目录");
  const save = dialog.getByRole("button", { name: "保存修改" });
  await expect(path).toHaveValue("project1/");
  await expect(save).toBeEnabled();
  await path.fill("project2/");
  await expect(save).toBeDisabled();
  await dialog.getByRole("button", { name: "校验目录", exact: true }).click();
  await expect(dialog.getByRole("status")).toContainText("3 条 Episode");
  await path.fill("project3/");
  await expect(save).toBeDisabled();
  await path.fill("project1/");
  await expect(save).toBeEnabled();
  await dialog.getByRole("button", { name: /浏览目录|更换目录/ }).click();
  await dialog.getByRole("button", { name: "授权根目录" }).click();
  await dialog.getByRole("button", { name: "project2" }).click();
  await dialog.getByRole("button", { name: "使用此目录" }).click();
  await expect(path).toHaveValue("project2/");
  await expect(save).toBeEnabled();
  await dialog.getByLabel("数据集名称").fill("Rebound recording");
  await save.click();
  await expect(dialog).toHaveCount(0);
  const row = page.getByRole("row", { name: /Rebound recording/ });
  await expect(row.getByRole("cell", { name: "3", exact: true })).toBeVisible();
  await expect(row.getByRole("link")).toHaveAttribute(
    "href",
    "/datasets/" + item.dataset_id,
  );
  expect(submitted).toEqual({
    name: "Rebound recording",
    display_name: "",
    directory: {
      previous_location: original,
      location: replacement,
      input_revision: "revised-recording",
    },
  });
});
