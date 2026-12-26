import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { loginAsMember, submitLogin } from "./login";

/** 模拟登记版本使用的固定数据端口。 */
const datasetPort = {
  data_type: "pi.lerobot.dataset@1",
  unit: "DATASET",
  required: true,
  fields: ["dataset_id", "snapshot_id", "format", "episode_count"],
};

/** 模拟已登记的公开版本；浏览器回归不会调用真实七牛服务。 */
const modelOperator = {
  operator_id: "op_browser_model",
  version: "1",
  name: "浏览器模型算子",
  category: "大模型",
  source: "PLATFORM",
  availability: "UNAVAILABLE",
  description: "标注抓取结果",
  inputs: { input: datasetPort },
  outputs: { output: datasetPort },
  parameters_schema: {},
};
const modelDetailPath =
  "/operators/" + modelOperator.operator_id + "/versions/1";
const modelTestID = "mt_0123456789abcdef0123456789abcdef";

/** 普通 API 算子使用完整数据集测试，不复用模型 Episode 证据协议。 */
const apiOperator = {
  ...modelOperator,
  operator_id: "op_browser_http",
  name: "浏览器普通 API 算子",
  category: "普通 API",
};
const apiDetailPath = "/operators/" + apiOperator.operator_id + "/versions/1";
const apiRunID = "run_0123456789abcdef0123456789abcdef";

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
  // 浏览器验证表单和脱敏回填；真实网关的授权由 PostgreSQL 集成测试覆盖。
  const connection = {
    id: "kodo_fixture",
    bucket: "samples",
    prefix,
    download_origin: "https://samples.s3.cn-south-1.qiniucs.com",
    disabled: false,
    automation_read: false,
    result_only: false,
  };
  let saved = false;
  await page.route("**/internal/admin/storage", async (route) => {
    if (route.request().method() === "POST") {
      expect(route.request().postDataJSON()).not.toHaveProperty("allow_upload");
      expect(route.request().postDataJSON()).toMatchObject({
        bucket: connection.bucket,
        prefix,
        download_origin: connection.download_origin,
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
  const origin = page.getByLabel("HTTPS 下载地址");
  await origin.fill(connection.download_origin);
  await page.getByLabel("Access Key").fill(randomUUID());
  await page.getByLabel("Secret Key").fill(randomUUID());
  await page.getByRole("button", { name: "保存连接" }).click();
  const row = page.getByRole("row").filter({ hasText: prefix });
  await expect(row).toContainText("未授权");
  await row.getByRole("button", { name: "配置", exact: true }).click();
  await expect(origin).toHaveValue(connection.download_origin);
  await expect(page.getByLabel("Access Key")).toBeEmpty();
  await expect(page.getByLabel("Secret Key")).toBeEmpty();
  await page.keyboard.press("Escape");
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
    "managed-agents",
    "operators/managed/models",
  ]) {
    expect((await page.request.get("/internal/admin/" + path)).status()).toBe(
      403,
    );
  }
});

/** S3 空间不匹配走真实网关本地校验，不调用云端；失败后可改地址重试。 */
test("存储管理拒绝与配置空间不匹配的 S3 地址", async ({ page }) => {
  await adminLogin(page, "/admin/storage");
  await page.getByRole("button", { name: "添加录制来源" }).click();
  await page.getByLabel("空间", { exact: true }).fill("samples");
  await page.getByLabel("目录前缀").fill("input/");
  const origin = page.getByLabel("HTTPS 下载地址");
  await expect(origin).toHaveAccessibleDescription(/七牛官方 S3/);
  await origin.fill("https://other.s3.cn-south-1.qiniucs.com");
  await page.getByLabel("Access Key").fill(randomUUID());
  await page.getByLabel("Secret Key").fill(randomUUID());
  await page.getByRole("button", { name: "保存连接" }).click();
  await expect(
    page.getByText("S3 下载地址中的空间必须与配置空间一致"),
  ).toBeVisible();
  await expect(origin).toBeEditable();
});

/** 实际登记版本；成功探测使用明确的浏览器替身，私网失败走真实网关。 */
test("普通 API 直接登记 Base URL，连接可单独测试", async ({ page }) => {
  const id = "e2e.video_quality_" + randomUUID().slice(0, 8);
  const endpoint = "https://quality.example.test/private";
  const name = "视频清晰度检查 " + id;
  await page.setViewportSize({ width: 390, height: 844 });
  await adminLogin(page, "/admin/operators");
  await page.getByRole("button", { name: "登记算子", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "登记算子版本" });
  await expect(dialog.getByLabel("服务连接")).toHaveCount(0);
  await expect(dialog.getByLabel("模型 ID")).toHaveCount(0);
  await dialog.getByLabel("算子名称").fill(name);
  for (const label of ["算子标识", "版本", "公开说明", "系统提示词"]) {
    await expect(dialog.getByLabel(label, { exact: true })).toHaveCount(0);
  }
  const address = dialog.getByLabel("Base URL");
  const probe = dialog.getByRole("button", { name: "测试连接" });
  await expect(probe).toBeDisabled();
  await address.fill("https://127.0.0.1");
  await probe.click();
  await expect(dialog.getByRole("alert")).toContainText("仅允许公网 HTTPS");
  await page.route(
    "**/internal/admin/operators/test-connection",
    async (route) => {
      expect(route.request().postDataJSON()).toEqual({ base_url: endpoint });
      await route.fulfill({ status: 204 });
    },
  );
  await address.fill(endpoint);
  await expect(dialog.getByRole("alert")).toHaveCount(0);
  await probe.click();
  await expect(
    dialog.getByText("连接正常。此测试不验证算子执行。"),
  ).toBeVisible();
  await address.fill(endpoint + "/");
  await expect(
    dialog.getByText("连接正常。此测试不验证算子执行。"),
  ).toHaveCount(0);
  await expect(dialog.getByLabel("输入类型")).toHaveCount(0);
  await expect(dialog.getByLabel("输出类型")).toHaveCount(0);
  await expect(
    dialog.getByText("输入一个 LeRobot V3 数据集", { exact: false }),
  ).toBeVisible();
  expect(
    await dialog.evaluate((element) => element.scrollWidth),
  ).toBeLessThanOrEqual(
    await dialog.evaluate((element) => element.clientWidth),
  );
  await dialog.getByRole("button", { name: "登记版本" }).click();
  await expect(dialog).toBeHidden();
  await page.getByRole("searchbox", { name: "搜索登记算子" }).fill(id);
  await expect(page.getByRole("row").filter({ hasText: id })).toContainText(
    "LeRobot V3 数据集 → LeRobot V3 数据集",
  );

  await page.goto("/operators");
  await page.getByRole("searchbox", { name: "搜索算子" }).fill(id);
  const result = page.getByRole("link", { name: new RegExp(name) });
  await expect(result).toContainText("未开放执行");
  await result.press("Enter");
  await expect(page).toHaveURL(/[/]operators[/]api_[^/]+[/]versions[/]1$/);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await expect(page.getByRole("region", { name: "算子概览" })).toContainText(
    "LeRobot V3 数据集",
  );
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    390,
  );
  await expect(page.getByRole("main").getByText(endpoint)).toHaveCount(0);
});

/** 仅模型登记读取目录；通过浏览器替身验证请求，不创建云端资源。 */
test("模型目录只在大模型算子表单加载", async ({ page }) => {
  const modelID = "example/model";
  const name = "样本分析";
  const prompt = "按输入识别样本特征。";
  let directoryRequests = 0;
  let registered = false;
  await page.route("**/internal/admin/operators/managed/models", (route) => {
    directoryRequests++;
    return route.fulfill({ json: [modelID] });
  });
  await page.route("**/internal/admin/operators/managed", (route) => {
    expect(route.request().postDataJSON()).toEqual({
      name,
      model_id: modelID,
      prompt,
    });
    expect(route.request().headers()["idempotency-key"]).toBeTruthy();
    registered = true;
    return route.fulfill({ status: 201, json: {} });
  });
  await adminLogin(page, "/admin/managed-agents");
  await expect(page.getByLabel("七牛区域")).toBeVisible();
  await expect(page.getByLabel(/默认模型|模型 ID|智能体 ID/)).toHaveCount(0);
  await expect(page.getByRole("link", { name: "大模型供应商" })).toHaveCount(0);
  await page.getByRole("link", { name: "算子管理" }).click();
  await page.getByRole("button", { name: "登记算子", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "登记算子版本" });
  expect(directoryRequests).toBe(0);
  await dialog.getByLabel("算子类型").selectOption("managed");
  await expect(dialog.getByRole("link", { name: "AI智能体" })).toHaveAttribute(
    "href",
    "/admin/managed-agents",
  );
  await dialog.getByLabel("算子名称").fill(name);
  await expect(dialog.getByLabel("模型 ID")).toHaveValue("");
  await dialog.getByLabel("模型 ID").selectOption(modelID);
  await dialog.getByLabel("系统提示词").fill(prompt);
  await expect(dialog.getByLabel("Base URL")).toHaveCount(0);
  await dialog.getByRole("button", { name: "创建智能体并登记" }).click();
  await expect(dialog).toBeHidden();
  expect(directoryRequests).toBeGreaterThan(0);
  expect(registered).toBe(true);
});

/** 保存并重载AI智能体平台配置，更换地址时必须重填密钥。 */
test("管理员统一配置AI智能体，换原点需要重新填写 Key", async ({ page }) => {
  const origin = "https://agent.qiniuapi.com";
  const secret = randomUUID();
  await adminLogin(page, "/admin");
  await page.getByRole("link", { name: "AI智能体", exact: true }).click();
  await expect(page).toHaveURL("/admin/managed-agents");
  await expect(page.getByRole("heading", { name: "AI智能体" })).toBeVisible();
  await page.getByLabel("七牛区域").selectOption(origin);
  const key = page.getByLabel("AGENTAPI_API_KEY", { exact: true });
  await key.fill(secret);
  await page.getByRole("button", { name: "保存平台配置" }).click();
  await expect(page.getByText("配置已保存。", { exact: true })).toBeVisible();
  await expect(key).toBeEmpty();
  await page.reload();
  await expect(page.getByLabel("七牛区域")).toHaveValue(origin);
  await expect(key).toBeEmpty();
  const settings = await page.request.get("/internal/admin/managed-agents");
  expect(settings.ok()).toBe(true);
  const body = await settings.text();
  expect(body).not.toContain(secret);
  expect(body).not.toContain("default_model_id");
  await page.getByLabel("七牛区域").selectOption("https://agent.sufyapi.com");
  await page.getByRole("button", { name: "保存平台配置" }).click();
  await expect(page.locator("form").getByRole("alert")).toContainText(
    "AGENTAPI_API_KEY",
  );
});

/** 用网关替身逐步返回写回和结果状态，验证浏览器不会自动提交或提前使用结果。 */
test("版本详情弹窗使用真实数据集并恢复原测试回执", async ({ page }) => {
  const managementPath = "/admin" + modelDetailPath;
  const endpoint = "/internal" + managementPath;
  const sources = "/internal/admin/operator-test-sources";
  let submitted = 0;
  let queried = 0;
  let complete = false;
  let failed = false;
  let inputRevision = "fixed_revision";
  const selection = {
    dataset_id: "dataset_recording",
    sample_id: "episode_sample",
    input_revision: "fixed_revision",
    camera_key: "cam_b",
    target_connection_id: "result",
  };
  const run = { test_id: modelTestID, selection };
  const output = {
    dataset_id: modelTestID,
    snapshot_id: "snap_browser_verified",
    format: "LEROBOT_V3",
    episode_count: 1,
  };
  await page.route("**/internal" + modelDetailPath, (route) =>
    route.fulfill({ json: modelOperator }),
  );
  await page.route("**" + endpoint, (route) =>
    route.fulfill({
      json: {
        operator: {
          ...modelOperator,
          availability: complete && !failed ? "AVAILABLE" : "UNAVAILABLE",
        },
        test_eligible: true,
        model_id: "fixture/vision-model",
      },
    }),
  );
  await page.route("**" + sources, (route) =>
    route.fulfill({
      json: {
        items: [
          {
            dataset_id: "dataset_recording",
            name: "实验录制",
            isolated: false,
          },
          ...(complete
            ? [
                {
                  dataset_id: output.dataset_id,
                  name: "隔离测试结果",
                  isolated: true,
                },
              ]
            : []),
        ],
      },
    }),
  );
  await page.route("**/internal/datasets/result-locations", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            connection_id: "result",
            bucket: "test-bucket",
            prefix: "outputs/",
          },
        ],
      },
    }),
  );
  await page.route("**" + sources + "/*", (route) =>
    route.fulfill({
      json: {
        samples: [
          {
            sample_id: "episode_sample",
            input_revision: inputRevision,
            episode: {
              episode_index: 3,
              length: 24,
              fps: 20,
              cameras: [
                { camera_key: "cam_a", from_seconds: 2, to_seconds: 3.2 },
                { camera_key: "cam_b", from_seconds: 4, to_seconds: 5.2 },
              ],
            },
          },
        ],
        empty: false,
        issues: [],
      },
    }),
  );
  await page.route("**" + endpoint + "/tests", async (route) => {
    expect(route.request().method()).toBe("POST");
    expect(route.request().headers()["idempotency-key"]).toBeTruthy();
    expect(route.request().postDataJSON()).toEqual({
      ...selection,
      confirm_external: true,
    });
    submitted++;
    await route.fulfill({ status: 202, json: { ...run, status: "QUEUED" } });
  });
  await page.route("**" + endpoint + "/tests/" + modelTestID, async (route) => {
    expect(route.request().method()).toBe("GET");
    queried++;
    if (failed) {
      await route.fulfill({
        json: {
          ...run,
          status: "FAILED",
          error: {
            code: "MODEL_REQUEST_FAILED",
            message: "七牛未能完成模型请求",
          },
        },
      });
      return;
    }
    await route.fulfill({
      json: complete
        ? { ...run, output, status: "SUCCEEDED", label: "failure" }
        : { ...run, status: "WRITING" },
    });
  });
  await adminLogin(page, modelDetailPath);
  await expect(
    page.getByRole("heading", { name: modelOperator.name }),
  ).toBeVisible();
  const dataset = page.getByRole("region", { name: "准备数据集" });
  for (const format of ["meta/", "Parquet", "MP4"]) {
    await expect(dataset).toContainText(format);
  }
  const inputs = page.getByRole("table", { name: "输入端口" });
  await expect(inputs).toBeHidden();
  await page.getByText("端口、参数与 API 接入", { exact: true }).click();
  await expect(inputs).toContainText("DATASET");
  await expect(inputs).toContainText("snapshot_id");
  await expect(page.getByText("调用独立测试", { exact: true })).toHaveCount(0);

  const trigger = page.getByRole("button", { name: "测试算子" });
  const dialog = page.getByRole("dialog", { name: "测试算子" });
  await trigger.click();
  await expect(dialog).toBeVisible();
  await expect(page).toHaveURL(modelDetailPath);
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(trigger).toBeFocused();
  await trigger.click();
  const runButton = dialog.getByRole("button", { name: "运行测试" });
  await expect(dialog.getByText("fixture/vision-model")).toBeVisible();
  const confirm = dialog.getByRole("checkbox", {
    name: "确认发送所选相机的抽样画面到七牛",
  });
  await expect(runButton).toBeDisabled();
  await expect(confirm).toBeDisabled();
  const input = dialog.getByRole("combobox", { name: "输入数据集" });
  await input.selectOption("dataset_recording");
  const episode = dialog.getByRole("combobox", {
    name: "Episode",
    exact: true,
  });
  await episode.selectOption("episode_sample");
  const camera = dialog.getByRole("combobox", { name: "取样相机" });
  await camera.selectOption("cam_a");
  await expect(confirm).toBeDisabled();
  await dialog
    .getByRole("combobox", { name: "测试结果区" })
    .selectOption("result");
  await confirm.check();
  await camera.selectOption("cam_b");
  await expect(dialog.getByText("相机视频时间窗：4 至 5.2 秒")).toBeVisible();
  await expect(confirm).not.toBeChecked();
  await expect(runButton).toBeDisabled();
  await confirm.check();
  await runButton.click();
  await expect(dialog.getByText("正在写入并校验结果数据集…")).toBeVisible();
  await expect(
    dialog.getByRole("button", { name: "用此结果继续测试" }),
  ).toHaveCount(0);
  await expect(page).toHaveURL(modelDetailPath + "?test=" + modelTestID);
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(trigger).toBeFocused();
  complete = true;
  await page.reload();
  await expect(dialog.getByRole("status")).toContainText(
    "结果数据集已写入并通过回读校验",
  );
  await expect(dialog.getByRole("status")).toContainText(output.snapshot_id);
  await expect(dialog.getByRole("status")).toContainText(
    "Episode 任务标签：failure",
  );
  await expect(dialog.getByRole("link", { name: "工作流" })).toHaveAttribute(
    "href",
    "/workflows",
  );
  expect(submitted).toBe(1);
  expect(queried).toBeGreaterThanOrEqual(2);

  await dialog.getByRole("button", { name: "查看结果数据集" }).click();
  const preview = dialog.getByRole("region", { name: "结果数据集预览" });
  await expect(preview).toContainText("Episode 3 · 24 帧 · 20 FPS");
  await expect(preview).toContainText("cam_b：4–5.2 秒");
  await dialog.getByRole("button", { name: "用此结果继续测试" }).click();
  await expect(input).toHaveValue(output.dataset_id);
  await expect(confirm).not.toBeChecked();
  await expect(runButton).toBeDisabled();
  await expect(page).toHaveURL(modelDetailPath);
  await page.goto(managementPath);
  const usage = page.getByRole("region", { name: "运行完整数据集" });
  await expect(usage).toContainText("数据集输入 → 大模型算子");
  await expect(usage.getByRole("link", { name: "前往工作流" })).toBeVisible();
  await trigger.click();
  await expect(dialog).toBeVisible();
  await expect(page).toHaveURL(managementPath);

  failed = true;
  const receiptPath = managementPath + "?test=" + modelTestID;
  await page.goto(receiptPath);
  const failure = dialog.getByRole("alert");
  await expect(failure).toContainText("MODEL_REQUEST_FAILED");
  await expect(failure).toContainText(modelTestID);
  await expect(usage.getByRole("link", { name: "前往工作流" })).toHaveCount(0);
  const backToForm = dialog.getByRole("button", { name: "返回测试表单" });
  await backToForm.click();
  await expect(input).toHaveValue(selection.dataset_id);
  await expect(episode).toHaveValue(selection.sample_id);
  await expect(camera).toHaveValue(selection.camera_key);
  await expect(
    dialog.getByRole("combobox", { name: "测试结果区" }),
  ).toHaveValue(selection.target_connection_id);
  await expect(confirm).not.toBeChecked();
  await expect(runButton).toBeDisabled();

  inputRevision = "updated_revision";
  await page.goto(receiptPath);
  await backToForm.click();
  await expect(dialog.getByRole("alert")).toContainText("Episode 已变化");
  await expect(episode).toHaveValue("");
  await expect(confirm).toBeDisabled();
  await episode.selectOption(selection.sample_id);
  await camera.selectOption(selection.camera_key);
  await expect(confirm).toBeEnabled();
  await expect(runButton).toBeDisabled();
  expect(submitted).toBe(1);
});

/** 普通算子的公开和管理详情共用完整数据集 TEST 弹窗及管理员回执。 */
test("普通 API 算子详情运行完整数据集测试", async ({ page }) => {
  const endpoint = "/internal/admin" + apiDetailPath;
  let submitted = 0;
  let queried = 0;
  await page.route("**/internal/auth/me", (route) =>
    route.fulfill({
      json: {
        id: "admin_browser",
        email: "admin@example.test",
        name: "浏览器管理员",
        role: "platform_admin",
        disabled: false,
        created_at: "2026-01-01T00:00:00Z",
      },
    }),
  );
  await page.route("**/internal" + apiDetailPath, (route) =>
    route.fulfill({
      json: {
        ...apiOperator,
        availability: queried > 0 ? "AVAILABLE" : "UNAVAILABLE",
      },
    }),
  );
  await page.route("**" + endpoint, (route) =>
    route.fulfill({
      json: {
        operator: {
          ...apiOperator,
          availability: queried > 0 ? "AVAILABLE" : "UNAVAILABLE",
        },
        test_eligible: false,
      },
    }),
  );
  await page.route("**/internal/datasets?*", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            dataset_id: "dataset_complete_input",
            name: "完整实验录制",
            format: "LEROBOT_V3",
            source: "KODO",
          },
          {
            dataset_id: "dataset_test_target",
            name: "算子测试目标",
            format: "LEROBOT_V3",
            source: "TARGET",
          },
        ],
      },
    }),
  );
  await page.route("**" + endpoint + "/runs", async (route) => {
    expect(route.request().method()).toBe("POST");
    expect(route.request().headers()["idempotency-key"]).toBeTruthy();
    expect(route.request().postDataJSON()).toEqual({
      dataset_id: "dataset_complete_input",
      target_dataset_id: "dataset_test_target",
      confirm_external: true,
    });
    submitted++;
    await route.fulfill({
      status: 202,
      json: {
        run_id: apiRunID,
        operator_id: apiOperator.operator_id,
        operator_version: "1",
        status: "QUEUED",
        steps: [{ node_id: "operator", status: "QUEUED" }],
      },
    });
  });
  await page.route("**" + endpoint + "/runs/" + apiRunID, async (route) => {
    queried++;
    await route.fulfill({
      json: {
        run_id: apiRunID,
        operator_id: apiOperator.operator_id,
        operator_version: "1",
        status: "SUCCEEDED",
        output: {
          dataset_id: "dataset_test_output",
          snapshot_id: "snapshot_test_output",
          format: "LEROBOT_V3",
          episode_count: 12,
        },
        steps: [{ node_id: "operator", status: "SUCCEEDED" }],
      },
    });
  });

  await page.goto(apiDetailPath);
  await expect(page.getByRole("button", { name: "测试算子" })).toBeVisible();
  await expect(page.getByText("未开放工作流执行")).toBeVisible();
  await page.getByText("端口、参数与 API 接入", { exact: true }).click();
  await expect(page.getByText("POST", { exact: true })).toBeVisible();
  await expect(
    page.getByText("/v1/runs/{run_id}", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText("operator:read", { exact: true })).toHaveCount(0);

  await page.getByRole("button", { name: "测试算子" }).click();
  const dialog = page.getByRole("dialog", { name: "测试算子" });
  await expect(dialog).toContainText("完整 LeRobot V3 数据集");
  await dialog
    .getByRole("combobox", { name: "输入数据集" })
    .selectOption("dataset_complete_input");
  await dialog
    .getByRole("combobox", { name: "输出目标数据集" })
    .selectOption("dataset_test_target");
  await dialog
    .getByRole("checkbox", {
      name: "确认将完整输入数据集发送给该普通 API 算子",
    })
    .check();
  await dialog.getByRole("button", { name: "运行测试" }).click();
  await expect(page).toHaveURL(apiDetailPath + "?run=" + apiRunID);
  await expect(dialog.getByRole("status")).toContainText(
    "普通 API 算子测试已完成",
  );
  await expect(dialog.getByRole("status")).toContainText("dataset_test_output");
  await expect(page.getByText("可在画布使用")).toBeVisible();
  await expect(dialog).toBeVisible();
  expect(submitted).toBe(1);
  expect(queried).toBeGreaterThanOrEqual(1);

  await page.goto("/admin" + apiDetailPath);
  await expect(page.getByRole("button", { name: "测试算子" })).toBeVisible();
  await expect(page.getByText("可在画布使用")).toBeVisible();
});

/** 成员打开带测试编号的详情链接时也只读取公开算子版本。 */
test("成员查看模型详情时不请求独立测试", async ({ page }) => {
  let adminRequests = 0;
  await page.route("**/internal" + modelDetailPath, (route) =>
    route.fulfill({ json: modelOperator }),
  );
  await page.route("**/internal/admin/**", (route) => {
    adminRequests++;
    return route.fulfill({ status: 403 });
  });
  await loginAsMember(page);
  await page.goto(modelDetailPath + "?test=" + modelTestID);
  await expect(
    page.getByRole("heading", { name: modelOperator.name }),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "测试算子" })).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(adminRequests).toBe(0);
});

/** 区分可查询、具备测试资格及有获准数据源三个条件。 */
test("绑定决定测试入口，无授权录制时提示登记", async ({ page }) => {
  let eligible = true;
  await page.route("**/internal" + modelDetailPath, (route) =>
    route.fulfill({ json: modelOperator }),
  );
  await page.route("**/internal/admin" + modelDetailPath, (route) =>
    route.fulfill({
      json: { operator: modelOperator, test_eligible: eligible },
    }),
  );
  await page.route("**/internal/admin/operator-test-sources", (route) =>
    route.fulfill({ json: { items: [] } }),
  );
  await adminLogin(page, modelDetailPath);
  await page.getByRole("button", { name: "测试算子" }).click();
  const dialog = page.getByRole("dialog", { name: "测试算子" });
  await expect(dialog.getByText("暂无可用数据集")).toBeVisible();
  await expect(
    dialog.getByRole("link", { name: "前往数据集" }),
  ).toHaveAttribute("href", "/datasets");
  await expect(dialog.getByRole("button", { name: "运行测试" })).toHaveCount(0);

  eligible = false;
  for (const path of [modelDetailPath, "/admin" + modelDetailPath]) {
    const registration = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname ===
        "/internal/admin" + modelDetailPath,
    );
    await page.goto(path);
    await registration;
    await expect(
      page.getByRole("heading", { name: modelOperator.name }),
    ).toBeVisible();
    await expect(page.getByRole("button", { name: "测试算子" })).toHaveCount(0);
  }

  await page.route("**/internal" + modelDetailPath, (route) =>
    route.fulfill({ status: 404, json: { code: "NOT_FOUND" } }),
  );
  await page.goto(modelDetailPath);
  await expect(page.getByText("算子版本不可用")).toBeVisible();
  await expect(page.getByRole("region", { name: "算子概览" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "测试算子" })).toHaveCount(0);
});
