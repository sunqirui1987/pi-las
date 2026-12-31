/** 校验访客登录后返回工作台的目标和运行弹窗深链，不请求登录接口。 */
import test from "node:test";
import assert from "node:assert/strict";
import {
  isPublicPage,
  loginDestination,
} from "../src/features/accounts/console-routes.ts";
import { taskReceiptHref } from "../src/adapters/task-center/tasks.ts";
import {
  workflowHistoryPath,
  workflowHistorySelection,
} from "../src/adapters/workflows/workflows.ts";

const workflow = "flow_" + "a".repeat(32);
const run = "run_" + "b".repeat(32);
const origin = "https://console.example.test";

/** 只允许独立首页和登录页面直接渲染，登录后不回到公开页。 */
test("产品首页和独立登录页均不挂载受保护的业务区", () => {
  for (const path of ["/", "/login"]) {
    assert.equal(isPublicPage(path), true);
    assert.equal(
      loginDestination("user", origin + "/login?next=" + path),
      "/operators",
    );
  }
  for (const path of [
    "/workflows",
    "/api-keys",
    "/admin",
    "/datasets",
    "/login/workflows",
    "/invite",
  ]) {
    assert.equal(isPublicPage(path), false);
  }
  assert.equal(loginDestination("user", origin + "/login"), "/operators");
});

/** 登录前后保持用户明确选择的运行，不能丢掉查询参数。 */
test("任务中心、卡片和登录回跳共用运行弹窗地址", () => {
  const path = taskReceiptHref({
    kind: "workflow",
    resource_id: workflow,
    id: run,
  });
  const login = new URL("/login", origin);
  login.searchParams.set("next", path);
  assert.equal(loginDestination("user", login.href), path);
  assert.equal(path, workflowHistoryPath(workflow, run));
  assert.deepEqual(
    workflowHistorySelection(new URL(path, origin).searchParams),
    { historyID: workflow, runID: run },
  );
  const list = new URL(workflowHistoryPath(workflow), origin);
  assert.deepEqual(workflowHistorySelection(list.searchParams), {
    historyID: workflow,
    runID: "",
  });
});

/** 拒绝无效地址与超出当前角色范围的跳转。 */
test("无效编号不触发查询，登录后不跳转到外部或未授权区域", () => {
  const params = new URLSearchParams({ history: "..", run });
  assert.deepEqual(workflowHistorySelection(params), {
    historyID: "",
    runID: "",
  });
  params.set("history", workflow);
  params.set("run", "..");
  assert.equal(workflowHistorySelection(params).runID, "");
  const login = origin + "/login?next=";
  assert.equal(
    loginDestination("user", login + "//other.example.test"),
    "/operators",
  );
  assert.equal(loginDestination("user", login + "/admin"), "/operators");
  assert.equal(loginDestination("user", login + "/api-keys"), "/api-keys");
  assert.equal(loginDestination("platform_admin", login + "/admin"), "/admin");
});
