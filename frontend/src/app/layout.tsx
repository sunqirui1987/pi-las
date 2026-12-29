import type { Metadata } from "next";
import type { ReactNode } from "react";
import { SessionBoundary } from "../features/accounts/session-boundary";
import { TaskCenter } from "../features/task-center/task-center";
import "./styles.css";
import "./workspace.css";
import "./modal.css";
import "./task-center.css";

export const metadata: Metadata = { title: "PI-LAS · 具身智能数据工作台" };

/** 控制台页面共用的语言和样式入口。 */
export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="zh-CN">
      <body>
        <SessionBoundary workspaceOverlay={<TaskCenter />}>
          {children}
        </SessionBoundary>
      </body>
    </html>
  );
}
