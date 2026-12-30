/** 验证文档入口不依赖算子目录，并核对成员查阅和复制示例时的请求范围。 */
import {
  h,
  member,
  mount,
  screen,
  click,
  fireEvent,
  failure,
} from "./console.mjs";
import assert from "node:assert/strict";
import test from "node:test";
import Catalog from "../src/app/operators/page.tsx";
import Guide from "../src/app/operators/docs/development/page.tsx";

const guidePath = "/operators/docs/development";

/** 读取广场失败后仍能通过独立链接打开文档。 */
test("算子目录不可用时保留开发文档入口", async (t) => {
  mount(t, h(Catalog.default), {
    "GET /internal/operators": failure(503, "目录暂不可用"),
  });
  await screen.findByRole("button", { name: /重试/ });
  const link = screen.getByRole("link", { name: "算子开发文档" });
  assert.equal(link.getAttribute("href"), guidePath);
});

/** 文档只依赖工作台会话，章节链接均有目标，复制不附加界面文本。 */
test("成员可定位章节、复制 Go 文件并返回广场", async (t) => {
  const { calls } = mount(
    t,
    h(Guide.default),
    { "GET /internal/auth/me": member },
    guidePath,
  );
  const nav = await screen.findByRole("navigation", { name: "开发文档目录" });
  const chapters = nav.querySelectorAll("a");
  assert.ok(chapters.length > 0);
  for (const link of chapters) {
    const heading = document.getElementById(link.hash.slice(1));
    assert.equal(heading?.textContent, link.textContent);
  }
  const writeText = t.mock.fn();
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  t.after(() => {
    Reflect.deleteProperty(navigator, "clipboard");
  });
  fireEvent.click(screen.getByText("task.go"));
  await click("复制 task.go");
  await screen.findByText("已复制");
  const code = writeText.mock.calls[0].arguments[0];
  assert.match(code, /^\/\/ 本文件/);
  assert.match(code, /package normalizetext/);
  assert.match(code, /func \(\*Task\) Submit\(/);
  assert.equal(
    screen.getByRole("link", { name: "返回算子广场" }).getAttribute("href"),
    "/operators",
  );
  assert.deepEqual(
    calls.map((request) => request.key),
    ["GET /internal/auth/me"],
  );
});
