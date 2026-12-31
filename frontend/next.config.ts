import { fileURLToPath } from "node:url";
import type { NextConfig } from "next";

/** 将同源控制台请求转发至 Go，保持会话 Cookie 和浏览器原点校验。 */
const config: NextConfig = {
  output: "standalone",
  devIndicators: false,
  agentRules: false,
  // 导出会逐个回读七牛对象，避免代理在 30 秒时提前中断。
  experimental: {
    agentUpgrade: false,
    proxyTimeout: 15 * 60 * 1000,
    // 同源转发必须容纳完整测试文件，各入口仍由 Go 分别限长。
    proxyClientMaxBodySize: "256mb",
  },
  turbopack: { root: fileURLToPath(new URL(".", import.meta.url)) },
  async rewrites() {
    const gateway = process.env.PILAS_GATEWAY_URL || "http://127.0.0.1:8080";
    return [
      { source: "/internal/:path*", destination: gateway + "/internal/:path*" },
      { source: "/v1/:path*", destination: gateway + "/v1/:path*" },
      {
        source: "/device/v1/capture",
        destination: gateway + "/device/v1/capture",
      },
      { source: "/healthz", destination: gateway + "/healthz" },
    ];
  },
};

export default config;
