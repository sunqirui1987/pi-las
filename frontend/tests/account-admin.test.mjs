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
import Home from "../src/app/page.tsx";
import Login from "../src/app/login/page.tsx";
import Invite from "../src/app/invite/page.tsx";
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
  const { navigation } = mount(
    t,
    h(Login.default),
    {
      "GET /internal/auth/setup": { required: false },
      "POST /internal/auth/login": () =>
        failed ? failure(401, "账号信息错误") : member,
    },
    "/login?next=/datasets",
  );
  await screen.findByText("登录工作台");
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
});

/** 邀请片段立即从地址栏移除，兑换一次后跳转登录。 */
test("邀请令牌仅随接受请求发送", async (t) => {
  const token = "a".repeat(64);
  const { calls, navigation } = mount(
    t,
    h(Invite.default),
    { "POST /internal/auth/invitations/accept": undefined },
    "/invite#" + token,
  );
  assert.equal(location.hash, "");
  fill("[name=name]", "新成员");
  fill("[name=password]", "test-only-password");
  fireEvent.submit(element("form"));
  await until(() => navigation[0] === "/login");
  assert.equal(calls[0].body.token, token);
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

/** 邀请、筛选、停用以及退出失败后的重试共用已验证会话。 */
test("管理员筛选用户、邀请和停用账号", async (t) => {
  const { handlers, navigation, calls } = mount(
    t,
    h(AdminLayout.default, null, h(Users.default)),
    {
      "GET /internal/auth/me": () => failure(503, "暂不可用"),
      "GET /internal/admin/users": [admin, member],
      "POST /internal/admin/invitations": {
        token: "b".repeat(64),
        expires_at: "2028-01-01",
      },
      "PATCH /internal/admin/users/member": undefined,
      "POST /internal/auth/logout": () => failure(500, "重试"),
    },
    "/admin",
  );
  handlers["GET /internal/auth/me"] = admin;
  await click("重试");
  await screen.findByText(member.email);
  fill('[aria-label="平台角色"]', "user");
  fill('[aria-label="账号状态"]', "disabled");
  await click("清空条件");
  await click("停用账号");
  await click("确认停用");
  await until(() => calls.some((c) => c.body?.disabled));
  await click("邀请成员");
  fill("[name=email]", "new@example.com");
  await click("生成邀请链接");
  await screen.findByText("邀请链接");
  assert.match(element("dialog input").value, /invite#b{64}/);
  await click("关闭弹窗");
  await click("退出登录");
  await screen.findByText("无法退出，请重试。");
  handlers["POST /internal/auth/logout"] = undefined;
  await click("退出登录");
  await until(() => navigation[0] === "/login");
});

/** 签发后的密钥仅显示一次，撤销需要二次确认。 */
test("服务令牌显示和撤销", async (t) => {
  const { calls } = mount(
    t,
    h(Keys.default),
    {
      "GET /internal/admin/tokens": [{ id: "token", name: "标注管线" }],
      "POST /internal/admin/tokens": { secret: "temporary-value" },
      "DELETE /internal/admin/tokens/token": undefined,
    },
    "/api-keys",
  );
  await screen.findByText("标注管线");
  await click("生成 API Key");
  fill("[name=name]", "质检");
  fireEvent.submit(element("dialog form"));
  await screen.findByText("API Key 已生成");
  await click("关闭弹窗");
  assert.doesNotMatch(document.body.textContent, /temporary-value/);
  await click("撤销 API Key");
  await click("确认撤销");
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

/** 密钥失败保留、成功清空，网关版本不匹配可重试加载。 */
test("LAS 管理页处理读取和保存失败", async (t) => {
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
  handlers["GET " + path] = { configured: false };
  await click("重试");
  await screen.findByText("LAS · 北京");
  fill("#las-key", "local-test");
  fill("#ark-key", "optional");
  await click("保存火山数据湖配置");
  await screen.findByText("配置被拒绝");
  assert.equal(element("#las-key").value, "local-test");
  handlers["PUT " + path] = { configured: true, ark_configured: true };
  await click("保存火山数据湖配置");
  await screen.findByText("配置已保存。");
  assert.equal(element("#ark-key").value, "");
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
        s3_endpoint: "",
        download_domain: "https://test.example",
      },
      ["PUT " + path + "/src"]: () =>
        failure(400, "下载域名错误", "download_domain"),
      ["POST " + path]: undefined,
      ["PATCH " + path + "/src"]: undefined,
    },
    "/admin/storage",
  );
  await click("配置");
  await screen.findByDisplayValue("ak");
  await click("保存连接");
  await screen.findByText("下载域名错误");
  handlers["PUT " + path + "/src"] = undefined;
  fill("[name=download_domain]", "https://video.example");
  await click("保存连接");
  await until(() => !document.querySelector("dialog"));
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

/** 首次设置先校验确认密码，成功后只向普通登录传递邮箱和密码。 */
test("七牛首次设置可重试并自动登录", async (t) => {
  const { calls, navigation, handlers } = mount(
    t,
    h(Login.default),
    {
      "GET /internal/auth/setup": () => failure(500, "暂时不可用"),
      "POST /internal/auth/setup": () => failure(403, "设置码无效"),
      "POST /internal/auth/login": admin,
    },
    "/login",
  );
  await screen.findByText("无法读取工作台状态，请检查连接后重试。");
  handlers["GET /internal/auth/setup"] = { required: true };
  await click("重试");
  await screen.findByText("设置管理员");
  const password = "test-only-password";
  fill("[name=email]", admin.email);
  fill("[name=code]", "bad");
  fill("[name=password]", password);
  fill("[name=confirmation]", "different");
  await click("创建管理员并登录");
  await screen.findByText("两次输入的密码不一致。");
  assert.equal(calls.length, 2);
  fill("[name=confirmation]", password);
  await click("创建管理员并登录");
  await screen.findByText("设置码无效");
  handlers["POST /internal/auth/setup"] = undefined;
  fill("[name=code]", " sample-code ");
  await click("创建管理员并登录");
  await until(() => navigation[0] === "/operators");
  assert.deepEqual(calls[3].body, {
    code: "sample-code",
    email: admin.email,
    password,
  });
  assert.deepEqual(calls[4].body, { email: admin.email, password });
  assert.equal(document.querySelector("[name=code]"), null);
});

/** 管理员已落库后，即使自动登录失败，再次点击也只能重试普通登录。 */
test("设置后登录中断不会重放管理员创建", async (t) => {
  const { calls, handlers, navigation } = mount(
    t,
    h(Login.default),
    {
      "GET /internal/auth/setup": { required: true },
      "POST /internal/auth/setup": undefined,
      "POST /internal/auth/login": () => failure(503, "连接中断"),
    },
    "/login",
  );
  await screen.findByText("设置管理员");
  fill("[name=email]", admin.email);
  fill("[name=code]", "sample-code");
  fill("[name=password]", "test-only-password");
  fill("[name=confirmation]", "test-only-password");
  await click("创建管理员并登录");
  await screen.findByText(
    "管理员已创建，自动登录失败，请使用刚设置的账号登录。",
  );
  assert.equal(document.querySelector("[name=code]"), null);
  handlers["POST /internal/auth/login"] = admin;
  await click("登录");
  await until(() => navigation[0] === "/operators");
  assert.equal(
    calls.filter((call) => call.key === "POST /internal/auth/setup").length,
    1,
  );
});
