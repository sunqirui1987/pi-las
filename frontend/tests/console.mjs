/** 复用真实路由上下文与适配器，所有网络请求按方法和路径显式匹配。 */
import "./browser.mjs";
import assert from "node:assert/strict";
import { createElement as h } from "react";
import {
  render,
  cleanup,
  screen,
  fireEvent,
  waitFor,
  configure,
} from "@testing-library/react";
import { AppRouterContext } from "next/dist/shared/lib/app-router-context.shared-runtime.js";
import {
  PathnameContext,
  SearchParamsContext,
} from "next/dist/shared/lib/hooks-client-context.shared-runtime.js";
import { SessionBoundary } from "../src/features/accounts/session-boundary.tsx";
export { h, screen, fireEvent, waitFor };
configure({ asyncUtilTimeout: 2500 });
export const admin = {
  id: "admin",
  name: "管理员甲",
  role: "platform_admin",
  email: "admin@example.com",
  disabled: false,
};
export const member = {
  ...admin,
  id: "member",
  role: "user",
  name: "标注员乙",
  email: "user@example.com",
};

/** 构造可复核的业务失败响应，每次调用返回独立响应体。 */
export function failure(status, message, field) {
  return Response.json({ message, field }, { status });
}

/** 挂载一个页面，记录写入及跳转，未声明的请求在测试清理时报告。 */
export function mount(t, content, routes = {}, path = "/operators") {
  window.sessionStorage.clear();
  window.localStorage.clear();
  window.history.replaceState(null, "", path);
  const navigation = [];
  const calls = [];
  const unexpected = [];
  const handlers = { "GET /internal/auth/me": admin, ...routes };
  let saved = null;
  const browserCalls = [];
  t.mock.method(globalThis, "fetch", async (url, options) => {
    const { pathname, searchParams } = new URL(url, location.href);
    if (pathname === "/browser-login") {
      const action = options.headers.get("x-pi-las-login");
      browserCalls.push(action);
      const jwt = options.headers.get("authorization")?.slice(7);
      if (action === "save" || (action === "restore" && jwt && !saved))
        saved = jwt;
      if (action === "clear" && jwt === saved) saved = null;
      return Response.json({ auth_key: saved });
    }
    const key = (options.method ?? "GET") + " " + pathname;
    const request = {
      key,
      query: searchParams,
      body:
        typeof options.body === "string"
          ? JSON.parse(options.body)
          : options.body,
      options,
    };
    calls.push(request);
    if (!Object.hasOwn(handlers, key)) {
      unexpected.push(key);
      return failure(500, "未声明的测试请求");
    }
    const handler = handlers[key];
    const value =
      typeof handler === "function" ? await handler(request) : handler;
    if (value instanceof Response) {
      return value;
    }
    if (value === undefined) {
      return new Response(null, { status: 204 });
    }
    return Response.json(value);
  });
  t.after(() => {
    cleanup();
    assert.deepEqual(unexpected, []);
  });
  /** 记录站内导航，避免启动 Next 或加载其他页面。 */
  function navigate(url) {
    navigation.push(url);
  }
  const router = { push: navigate, replace: navigate, prefetch: t.mock.fn() };
  const tree = h(
    AppRouterContext.Provider,
    { value: router },
    h(
      PathnameContext.Provider,
      { value: location.pathname },
      h(
        SearchParamsContext.Provider,
        { value: new URLSearchParams(location.search) },
        h(SessionBoundary, null, content),
      ),
    ),
  );
  const view = render(tree);
  return { browserCalls, calls, navigation, handlers, ...view };
}

/** 按按钮的无障碍名称触发操作，等待异步数据到达。 */
export async function click(name) {
  const button = await screen.findByRole("button", { name });
  fireEvent.click(button);
}

/** 找不到目标时报告对应选择器。 */
export function element(selector) {
  const found = document.querySelector(selector);
  assert.ok(found, "找不到 " + selector);
  return found;
}

/** 填写原生表单控件并触发 React 变更事件。 */
export function fill(selector, value) {
  fireEvent.change(element(selector), { target: { value } });
}

/** 等待可观察结果，避免以固定延时猜测 HTTP 完成时间。 */
export async function until(check) {
  await waitFor(() => assert.ok(check()));
}
