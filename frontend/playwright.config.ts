import { defineConfig } from "@playwright/test";

/** 浏览器回归使用已启动的同源控制台，不自动注入任何应用凭证。 */
export default defineConfig({
  testDir: "./e2e",
  // 同一个测试账号只允许一份会话，不能跨用例并发登录。
  workers: 1,
  use: {
    baseURL: process.env.PILAS_E2E_ORIGIN,
    channel: process.env.PILAS_E2E_BROWSER_CHANNEL,
    viewport: { width: 1600, height: 900 },
  },
});
