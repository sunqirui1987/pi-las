/** 新标签页通过工作台同源入口恢复登录，测试仅使用合成凭证。 */
import test from "node:test";
import assert from "node:assert/strict";
import { NextRequest } from "next/server.js";
import { POST } from "../src/app/browser-login/route.ts";

const jwt = (exp) =>
  "header." +
  Buffer.from(JSON.stringify({ exp })).toString("base64url") +
  ".signature";

function call(
  action,
  {
    key,
    cookie,
    origin = "https://console.example.test",
    site = "same-origin",
  } = {},
) {
  const headers = new Headers({
    origin,
    "sec-fetch-site": site,
    "X-PI-LAS-Login": action,
  });
  if (key) headers.set("Authorization", "Bearer " + key);
  if (cookie) headers.set("Cookie", cookie);
  return POST(
    new NextRequest(origin + "/browser-login", { method: "POST", headers }),
  );
}

test("新标签恢复同一 JWT，过期时间不延长，旧登录不可清除新登录", async () => {
  const key = jwt(Math.floor(Date.now() / 1000) + 300);
  const saved = await call("save", { key });
  const cookie = saved.headers.get("set-cookie");
  assert.match(cookie, /HttpOnly/i);
  assert.match(cookie, /SameSite=strict/i);
  assert.match(cookie, /Secure/i);
  assert.match(cookie, /Path=\/browser-login/i);
  assert.ok(Number(cookie.match(/Max-Age=(\d+)/i)[1]) <= 300);
  const stored = cookie.split(";")[0];
  const restored = await call("restore", { cookie: stored });
  assert.equal((await restored.json()).auth_key, key);
  assert.match(restored.headers.get("cache-control"), /no-store/);
  assert.equal(restored.headers.get("set-cookie"), null);
  const stale = await call("clear", {
    cookie: stored,
    key: "old.payload.signature",
  });
  assert.equal(stale.headers.get("set-cookie"), null);
  const clear = await call("clear", { key, cookie: stored });
  assert.match(clear.headers.get("set-cookie"), /Max-Age=0/);
});

test("只允许同源浏览器请求，拒绝旧 Key 和到期 JWT，不串用其他端口的 Cookie", async () => {
  const key = jwt(Math.floor(Date.now() / 1000) + 300);
  const origin = "http://127.0.0.1:3000";
  const saved = await call("restore", { origin, key });
  const cookie = saved.headers.get("set-cookie").split(";")[0];
  assert.equal(
    (await call("restore", { origin, cookie, site: "same-site" })).status,
    403,
  );
  assert.equal(
    (await call("restore", { origin, cookie, site: "cross-site" })).status,
    403,
  );
  assert.equal((await call("save", { origin, key: "old-key" })).status, 400);
  assert.equal(
    (await call("save", { origin, key: jwt(1) })).headers.get("set-cookie"),
    null,
  );
  assert.equal(
    (
      await (
        await call("restore", { origin: "http://127.0.0.1:13000", cookie })
      ).json()
    ).auth_key,
    null,
  );
});
