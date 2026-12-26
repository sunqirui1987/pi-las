import { fileURLToPath } from "node:url";
import type { NextConfig } from "next";

/** 将同源控制台请求转发至 Go，保持会话 Cookie 和浏览器原点校验。 */
const config: NextConfig = {
  devIndicators: false,
  agentRules: false,
  experimental: { agentUpgrade: false },
  turbopack: { root: fileURLToPath(new URL(".", import.meta.url)) },
  async rewrites() {
    const gateway = process.env.PILAS_GATEWAY_URL || "http://127.0.0.1:8080";
    return [
      { source: "/internal/:path*", destination: gateway + "/internal/:path*" },
    ];
  },
};

export default config;
