import type { Metadata } from "next";
import type { ReactNode } from "react";
import { SessionBoundary } from "../features/accounts/session-boundary";
import "@xyflow/react/dist/style.css";
import "./styles.css";
import "./workspace.css";
import "./modal.css";

export const metadata: Metadata = { title: "PI-LAS · 数据工作流" };

/** 控制台页面共用的语言和样式入口。 */
export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="zh-CN">
      <body>
        <SessionBoundary>{children}</SessionBoundary>
      </body>
    </html>
  );
}
