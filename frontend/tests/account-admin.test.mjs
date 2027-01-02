/** 覆盖公共入口、成员会话和管理员在同源控制台的配置操作。 */
import {
  h,
  admin,
  member,
  mount,
  screen,
  fireEvent,
  click,
  fill,
  element,
  until,
  failure,
} from "./console.mjs";
import assert from "node:assert/strict";
import test from "node:test";
import { send } from "../src/adapters/shared/http.ts";
import { saveLogin, loginToken } from "../src/adapters/shared/browser-login.ts";
import Home from "../src/app/page.tsx";
import Login from "../src/app/login/page.tsx";
import { ConsoleShell } from "../src/app/_components/console-shell.tsx";
import AdminLayout from "../src/app/admin/layout.tsx";
import Users from "../src/app/admin/page.tsx";
import Storage from "../src/app/admin/storage/page.tsx";
import LAS from "../src/app/admin/las-connection/page.tsx";
import Model from "../src/app/admin/model-connection/page.tsx";
import Keys from "../src/app/api-keys/page.tsx";

/** 已登录访客可以检查动作示例并回到算子列表。 */
test("首页按动作切换示意图并解析本人会话", async (t) => {
  mount(t, h(Home.default), {}, "/");
  await screen.findByText("进入工作台");
  const steps = element('[aria-label="切换动作片段"]').querySelectorAll(
    "button",
  );
  fireEvent.click(steps[1]);
  assert.equal(steps[1].getAttribute("aria-pressed"), "true");
  assert.equal(element(".demo-image").dataset.pose, "grip");
});

/** 登录出错保留输入，修正后只恢复允许的业务地址。 */
test("登录失败保留邮箱，成功后恢复数据集路径", async (t) => {
  let failed = true;
  const { browserCalls, calls, navigation } = mount(
    t,
    h(Login.default),
    {
      "POST /internal/auth/login": () =>
        failed
          ? failure(401, "账号信息错误")
          : {
              ...member,
              auth_key: "header.payload.signature",
              expires_at: "2030-01-01T00:00:00Z",
            },
    },
    "/login?next=/datasets",
  );
  await screen.findByText("登录工作台");
  assert.equal(calls.length, 0);
  assert.equal(element("[name=password]").autocomplete, "current-password");
  assert.equal(element("[name=password]").hasAttribute("maxlength"), false);
  fill("[name=email]", member.email);
  fill("[name=password]", "sample-password");
  await click("显示密码");
  assert.equal(element("[name=password]").type, "text");
  await click("登录");
  await screen.findByText("账号信息错误");
  assert.equal(element("[name=email]").value, member.email);
  failed = false;
  await click("登录");
  await until(() => navigation[0] === "/datasets");
  assert.equal(loginToken(), "header.payload.signature");
  assert.deepEqual(browserCalls, ["save"]);
  assert.equal(window.sessionStorage.getItem("pilas.login.jwt"), null);
  assert.equal(calls.at(-1).options.headers.has("Authorization"), false);
});

test("旧请求的 401 不清除新登录，退出只清除当次 JWT", async (t) => {
  let finish;
  const pending = new Promise((resolve) => {
    finish = resolve;
  });
  const { browserCalls, calls } = mount(
    t,
    h("span"),
    {
      "GET /internal/datasets": () => pending,
      "POST /internal/auth/logout": undefined,
    },
    "/login",
  );
  await saveLogin("first.payload.signature");
  const late = send("/internal/datasets");
  const options = calls.at(-1).options;
  assert.equal(
    options.headers.get("Authorization"),
    "Bearer first.payload.signature",
  );
  assert.equal(options.credentials, "omit");
  assert.equal(options.redirect, "error");
  await saveLogin("next.payload.signature");
  finish(failure(401, "登录已过期"));
  await assert.rejects(late, { status: 401 });
  await assert.rejects(send("https://other.invalid/internal/datasets"));
  await send("/internal/auth/logout", { method: "POST" });
  assert.equal(
    calls.at(-1).options.headers.get("Authorization"),
    "Bearer next.payload.signature",
  );
  assert.equal(loginToken(), null);
  assert.deepEqual(browserCalls, ["save", "save", "clear"]);
});

/** 成员从侧栏修改密码，失败可重试，成功后仅返回登录页。 */
test("侧栏支持本人修改密码", async (t) => {
  const key = "PUT /internal/auth/password";
  const { calls, handlers, navigation } = mount(
    t,
    h(ConsoleShell, { active: "operators" }, "工作台"),
    {
      "GET /internal/auth/me": member,
      [key]: () => failure(400, "当前密码不正确", "current_password"),
    },
  );
  await click(member.name + "，修改密码");
  fill("[name=current_password]", "old-password");
  fill("[name=password]", "   ");
  fill("[name=confirmation]", "   ");
  await click("保存密码");
  await screen.findByText("密码不能全为空白字符");
  fill("[name=password]", "old-password");
  fill("[name=confirmation]", "old-password");
  await click("保存密码");
  await screen.findByText("新密码不能与当前密码相同");
  fill("[name=password]", "短");
  fill("[name=confirmation]", "incorrect");
  await click("保存密码");
  await screen.findByText("两次输入的密码不一致");
  assert.equal(calls.length, 1);
  assert.equal(document.activeElement, element("[name=confirmation]"));
  fill("[name=confirmation]", "短");
  await click("保存密码");
  await screen.findByText("当前密码不正确");
  assert.equal(document.activeElement, element("[name=current_password]"));
  assert.equal(navigation.length, 0);
  handlers[key] = undefined;
  fill("[name=current_password]", "correct-password");
  await click("保存密码");
  await until(() => navigation[0] === "/login");
  assert.deepEqual(calls.at(-1).body, {
    current_password: "correct-password",
    password: "短",
  });
});

/** 管理员本人和普通成员的改密入口各自使用对应权限，不提供修改其他管理员的操作。 */
test("管理页区分本人、其他管理员与成员的改密操作", async (t) => {
  const peer = { ...admin, id: "peer", email: "peer@example.com" };
  const { calls, navigation } = mount(
    t,
    h(Users.default),
    {
      "GET /internal/admin/users": [admin, member, peer],
      "PUT /internal/admin/users/member/password": undefined,
      "PUT /internal/auth/password": undefined,
    },
    "/admin",
  );
  await screen.findByText("仅本人可改密");
  assert.equal(
    screen.queryByRole("button", { name: "修改密码 · " + peer.email }),
    null,
  );
  await click("修改密码 · " + member.email);
  assert.equal(document.querySelector("[name=current_password]"), null);
  fill("[name=password]", "new-password");
  fill("[name=confirmation]", "new-password");
  await click("保存密码");
  await screen.findByText("已修改 " + member.email + " 的密码");
  assert.deepEqual(calls.at(-1).body, { password: "new-password" });
  assert.equal(navigation.length, 0);
  await click("修改密码 · " + admin.email);
  fill("[name=current_password]", "old-password");
  fill("[name=password]", "new-password");
  fill("[name=confirmation]", "new-password");
  await click("保存密码");
  await until(() => navigation[0] === "/login");
  assert.equal(calls.at(-1).key, "PUT /internal/auth/password");
});

/** 权限不足及会话失效均不应加载管理员数据。 */
for (const [name, account, target] of [
  ["成员", member, "/operators"],
  ["未登录", () => failure(401, "请登录"), "/login?next=%2Fadmin"],
]) {
  test(name + "访问管理区只执行身份查询", async (t) => {
    const { calls, navigation } = mount(
      t,
      h(Users.default),
      { "GET /internal/auth/me": account },
      "/admin",
    );
    await until(() => navigation[0] === target);
    assert.equal(calls.length, 1);
  });
}

/** 添加、筛选、停用以及退出失败后的重试共用已验证会话。 */
test("管理员筛选用户、直接添加和停用账号", async (t) => {
  const { handlers, navigation, calls } = mount(
    t,
    h(AdminLayout.default, null, h(Users.default)),
    {
      "GET /internal/auth/me": () => failure(503, "暂不可用"),
      "GET /internal/admin/users": [admin, member],
      "POST /internal/admin/users": () => failure(409, "该邮箱已拥有账号"),
      "PATCH /internal/admin/users/member": undefined,
      "POST /internal/auth/logout": () => failure(500, "重试"),
    },
    "/admin",
  );
  await screen.findByRole("button", { name: "重试" });
  handlers["GET /internal/auth/me"] = admin;
  await click("重试");
  await screen.findByText(member.email);
  fill('[aria-label="平台角色"]', "user");
  fill('[aria-label="账号状态"]', "disabled");
  await click("清空条件");
  await click("停用账号");
  await click("确认停用");
  await until(() => calls.some((c) => c.body?.disabled));
  await click("添加用户");
  assert.equal(element("dialog [name=role]").value, "user");
  fill("[name=name]", "新管理员");
  fill("[name=email]", member.email);
  fill("[name=role]", "platform_admin");
  fill("[name=password]", "new-password");
  fill("[name=confirmation]", "new-password");
  await click("确认添加");
  await screen.findByText("该邮箱已拥有账号");
  const created = {
    ...admin,
    id: "new",
    email: "new@example.com",
    name: "新管理员",
  };
  handlers["POST /internal/admin/users"] = created;
  handlers["GET /internal/admin/users"] = [admin, member, created];
  fill("[name=email]", created.email);
  await click("确认添加");
  await screen.findByText(created.email);
  assert.deepEqual(
    calls.filter((call) => call.key === "POST /internal/admin/users").at(-1)
      .body,
    {
      name: created.name,
      email: created.email,
      role: "platform_admin",
      password: "new-password",
    },
  );
  assert.equal(document.querySelector("dialog"), null);
  await click("退出登录");
  await screen.findByText("无法退出，请重试。");
  handlers["POST /internal/auth/logout"] = undefined;
  await click("退出登录");
  await until(() => navigation[0] === "/login");
});

/** 管理员创建的工作台 Key 可由同一工作台的成员查看和复制。 */
test("成员可显示和复制管理员创建的 API Key，不能生成或删除", async (t) => {
  const writeText = t.mock.fn();
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  t.after(() => {
    Reflect.deleteProperty(navigator, "clipboard");
  });
  const { navigation, calls } = mount(
    t,
    h(Keys.default),
    {
      "GET /internal/auth/me": member,
      "POST /internal/tokens/display": [
        {
          id: "shared",
          name: "管理员密钥",
          state: "visible",
          secret: "shared-secret",
        },
        { id: "damaged", name: "损坏密钥", state: "unavailable" },
      ],
    },
    "/api-keys",
  );
  await screen.findByText("管理员密钥");
  screen.getByText(/无法解密/);
  assert.equal(screen.queryByRole("button", { name: "生成 API Key" }), null);
  assert.ok(!calls.some((c) => c.key === "POST /internal/tokens"));
  const link = screen.getByRole("link", { name: "API Keys" });
  assert.equal(link.closest("nav").getAttribute("aria-label"), "通用");
  assert.equal(link.getAttribute("href"), "/api-keys");
  assert.equal(link.getAttribute("aria-current"), "page");
  assert.equal(screen.queryByRole("link", { name: "平台管理" }), null);
  assert.equal(screen.queryByText("shared-secret"), null);
  await click("显示");
  assert.ok(screen.getByText("shared-secret"));
  await click("隐藏");
  assert.equal(screen.queryByText("shared-secret"), null);
  await click("复制 管理员密钥 的 API Key");
  assert.equal(writeText.mock.calls[0].arguments[0], "shared-secret");
  assert.equal(screen.queryByRole("button", { name: "删除" }), null);
  assert.equal(screen.queryByRole("columnheader", { name: "操作" }), null);
  assert.deepEqual(navigation, []);
});

/** 管理员使用工作台入口创建令牌，撤销需要二次确认。 */
test("管理员可以查看 API Key 到期时间，删除前二次确认", async (t) => {
  const { calls } = mount(
    t,
    h(Keys.default),
    {
      "POST /internal/tokens/display": () => [
        {
          id: "token",
          name: "标注管线",
          state: "visible",
          expires_at: "2030-01-01T00:00:00Z",
          secret: "test-original",
        },
      ],
      "POST /internal/tokens": { secret: "temporary-value" },
      "DELETE /internal/admin/tokens/token": undefined,
    },
    "/api-keys",
  );
  await screen.findByText("标注管线");
  screen.getByText("到期时间");
  screen.getByText("••••••••inal");
  await click("生成 API Key");
  fill("[name=name]", "质检");
  assert.equal(element("dialog select").value, "90");
  fireEvent.change(element("dialog select"), { target: { value: "custom" } });
  fill("[name=days]", "12");
  fireEvent.submit(element("dialog form"));
  await screen.findByText("API Key 已生成");
  assert.deepEqual(calls.find((c) => c.key === "POST /internal/tokens").body, {
    name: "质检",
    expires_in_days: 12,
  });
  await click("关闭弹窗");
  assert.doesNotMatch(document.body.textContent, /temporary-value/);
  await click("删除");
  await click("取消");
  assert.ok(!calls.some((c) => c.key.startsWith("DELETE")));
  await click("删除");
  await click("确认删除");
  await until(() => calls.some((c) => c.key.startsWith("DELETE")));
});

/** 换地址必须重新输入密钥，保存时不能传递前一服务的密钥。 */
test("切换模型服务清空密钥草稿", async (t) => {
  const path = "/internal/admin/model-connection";
  const { calls } = mount(
    t,
    h(Model.default),
    {
      ["GET " + path]: {
        base_url: "https://example.com/v1",
        configured: true,
        api_key: "old",
        default_model: "m",
      },
      ["PUT " + path]: ({ body }) => ({ ...body, configured: true }),
    },
    "/admin/model-connection",
  );
  await click("显示 API Key");
  fill("#model-api-key", "draft");
  await click("填入 Modelink 地址");
  assert.equal(element("#model-api-key").value, "");
  fill("#model-api-key", "new");
  fill("#default-video-model", "model-1");
  await click("保存大模型配置");
  await screen.findByText("配置已保存。");
  assert.equal(calls.at(-1).body.api_key, "new");
});

/** 管理员直接查看服务端回填的密钥，失败时保留草稿，成功后显示保存值。 */
test("LAS 管理页显示已保存的密钥并支持失败重试", async (t) => {
  const path = "/internal/admin/las-connection";
  const { handlers } = mount(
    t,
    h(LAS.default),
    {
      ["GET " + path]: () => failure(404, "缺少接口"),
      ["PUT " + path]: () => failure(400, "配置被拒绝"),
    },
    "/admin/las-connection",
  );
  await screen.findByText(/当前 Go 网关/);
  handlers["GET " + path] = {
    configured: true,
    las_default_api_key: "saved-fixture",
  };
  await click("重试");
  await screen.findByText("LAS · 北京");
  const key = element("#las-key");
  const save = screen.getByRole("button", { name: "保存火山数据湖配置" });
  assert.equal(key.type, "text");
  assert.equal(key.value, "saved-fixture");
  assert.equal(save.disabled, true);
  fill("#las-key", "");
  assert.equal(save.disabled, true);
  fill("#las-key", "local-test");
  await click("保存火山数据湖配置");
  await screen.findByText("配置被拒绝");
  assert.equal(element("#las-key").value, "local-test");
  handlers["PUT " + path] = ({ body }) => ({ ...body, configured: true });
  fill("#las-key", "  new-fixture  ");
  await click("保存火山数据湖配置");
  await screen.findByText("配置已保存。");
  assert.equal(key.value, "new-fixture");
  assert.equal(key.type, "text");
  assert.equal(save.disabled, true);
});

/** 验证录制连接编辑、字段级错误、结果用途与停用流程。 */
test("存储配置分开维护录制和交付目录", async (t) => {
  const path = "/internal/admin/storage";
  const { handlers, calls } = mount(
    t,
    h(Storage.default),
    {
      ["GET " + path]: [
        {
          id: "src",
          bucket: "recordings",
          prefix: "in/",
          purpose: "recording",
        },
      ],
      ["GET " + path + "/src"]: {
        access_key: "ak",
        secret_key: "sk",
        s3_endpoint: "https://s3.cn-south-1.qiniucs.com",
        download_domain: "https://test.example",
      },
      ["PUT " + path + "/src"]: () =>
        failure(400, "访问域名错误", "download_domain"),
      ["POST " + path]: undefined,
      ["PATCH " + path + "/src"]: undefined,
    },
    "/admin/storage",
  );
  await click("配置");
  await screen.findByDisplayValue("ak");
  await click("保存连接");
  await screen.findByText("访问域名错误");
  handlers["PUT " + path + "/src"] = undefined;
  assert.equal(element("[name=download_domain]").type, "text");
  assert.ok(screen.getByText("访问域名"));
  fill("[name=download_domain]", "cdn.example");
  await click("保存连接");
  await until(() => !document.querySelector("dialog"));
  assert.ok(calls.some((call) => call.body?.download_domain === "cdn.example"));
  await click("添加结果存储");
  for (const [name, value] of Object.entries({
    bucket: "review",
    prefix: "out/",
    s3_endpoint: "https://s3.cn-south-1.qiniucs.com",
    access_key: "ak2",
    secret_key: "sk2",
  })) {
    fill("[name=" + name + "]", value);
  }
  await click("保存连接");
  await until(() => calls.some((c) => c.body?.purpose === "result"));
  await click("停用");
  await click("确认修改");
  await until(() => calls.some((c) => c.body?.disabled));
});

/** 已进入工作台后，凭证失效不能继续显示之前加载的业务数据。 */
test("其他标签页更新登录后重新验权，业务 401 立即收起原有页面", async (t) => {
  const { calls, navigation, browserCalls } = mount(
    t,
    h("div", null, "已登录的工作台内容"),
    {
      "GET /internal/datasets": () => failure(401, "请登录后继续"),
    },
    "/workflows",
  );
  await screen.findByText("已登录的工作台内容");
  await saveLogin("browser.payload.signature");
  const marker = window.localStorage.getItem("pilas.login.changed");
  assert.ok(marker && !marker.includes("signature"));
  window.localStorage.setItem("pilas.login.changed", "from-other-tab");
  fireEvent(
    window,
    new window.StorageEvent("storage", {
      key: "pilas.login.changed",
      newValue: "from-other-tab",
    }),
  );
  await until(
    () => calls.filter((c) => c.key === "GET /internal/auth/me").length === 2,
  );
  await screen.findByText("已登录的工作台内容");
  assert.equal(
    calls.at(-1).options.headers.get("Authorization"),
    "Bearer browser.payload.signature",
  );
  assert.equal(calls.at(-1).options.credentials, "omit");
  await assert.rejects(send("/internal/datasets"), { status: 401 });
  await until(() => navigation[0] === "/login?next=%2Fworkflows");
  await until(() => !screen.queryByText("已登录的工作台内容"));
  assert.equal(loginToken(), null);
  assert.deepEqual(browserCalls, ["restore", "save", "restore", "clear"]);
});
