"use client";

import {
  Boxes,
  Database,
  FolderCog,
  KeyRound,
  LogOut,
  Workflow,
} from "lucide-react";
import Link from "next/link";
import type { ReactNode } from "react";
import { Brand } from "../../components/brand";
import { Feedback } from "../../components/feedback";
import { useAccount } from "../../features/accounts/session-boundary";
import { useLogout } from "../../features/accounts/use-logout";

/** 所有启用成员看到相同的工作台入口。 */
const workspaceLinks = [
  { id: "workflows", label: "工作流", icon: Workflow },
  { id: "operators", label: "算子广场", icon: Boxes },
  { id: "datasets", label: "数据集", icon: Database },
] as const;

/** 所有业务页面共用外壳，画布使用独立布局。 */
export function ConsoleShell({
  active,
  children,
}: {
  active: string;
  children: ReactNode;
}) {
  const account = useAccount();
  const { busy, error, leave } = useLogout();
  return (
    <div className="console-shell">
      <aside className="sidebar">
        <Brand />
        <div className="sidebar-section">
          <div className="eyebrow">工作台</div>
          <nav aria-label="工作台">
            {workspaceLinks.map(({ id, label, icon: Icon }) => (
              <Link
                key={id}
                href={"/" + id}
                aria-current={active === id ? "page" : undefined}
              >
                <Icon size={17} aria-hidden />
                {label}
              </Link>
            ))}
            {account.role === "platform_admin" && (
              <Link
                href="/api-keys"
                aria-current={active === "api-keys" ? "page" : undefined}
              >
                <KeyRound size={17} aria-hidden />
                API Keys
              </Link>
            )}
          </nav>
        </div>
        {account.role === "platform_admin" && (
          <div className="sidebar-section">
            <div className="eyebrow">设置</div>
            <nav aria-label="设置">
              <Link
                href="/admin"
                aria-current={active === "admin" ? "page" : undefined}
              >
                <FolderCog size={17} aria-hidden />
                平台管理
              </Link>
            </nav>
          </div>
        )}
        <div className="sidebar-account">
          <span className="avatar" aria-hidden>
            {Array.from(account.name)[0]}
          </span>
          <div className="sidebar-identity">
            <strong>{account.name}</strong>
            <small>
              {account.role === "platform_admin" ? "平台管理员" : "用户"}
            </small>
          </div>
          <button
            className="logout-button"
            aria-label="退出登录"
            title="退出登录"
            disabled={busy}
            onClick={() => void leave()}
          >
            <LogOut size={17} aria-hidden />
          </button>
          {error && <Feedback kind="error">{error}</Feedback>}
        </div>
      </aside>
      <main className="page-content">{children}</main>
    </div>
  );
}
