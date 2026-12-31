/** 所有成员共用业务导航，平台设置和 API Key 管理只对管理员可见。 */
"use client";

import {
  Boxes,
  Database,
  FolderCog,
  GitBranch,
  KeyRound,
  LogOut,
  RadioTower,
  SquarePen,
} from "lucide-react";
import Link from "next/link";
import { useState, type ReactNode } from "react";
import { Brand } from "../../components/brand";
import { Feedback } from "../../components/feedback";
import { SelfPasswordDialog } from "../../features/accounts/password-dialog";
import { useAccount } from "../../features/accounts/session-boundary";
import { useLogout } from "../../features/accounts/use-logout";

/** 所有启用成员看到相同的工作台入口。 */
const workspaceLinks = [
  { id: "workflows", label: "工作流", icon: GitBranch },
  { id: "operators", label: "算子广场", icon: Boxes },
  { id: "datasets", label: "数据集", icon: Database },
  { id: "capture-api", label: "数据采集 API", icon: RadioTower },
] as const;

/** 所有业务页面共用工作台外壳。 */
export function ConsoleShell({
  active,
  children,
}: {
  active: string;
  children: ReactNode;
}) {
  const account = useAccount();
  const [changingPassword, setChangingPassword] = useState(false);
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
              <Link
                href="/api-keys"
                aria-current={active === "api-keys" ? "page" : undefined}
              >
                <KeyRound size={17} aria-hidden />
                API Keys
              </Link>
            </nav>
          </div>
        )}
        <div className="sidebar-account">
          <button
            className="sidebar-profile"
            aria-label={account.name + "，修改密码"}
            title="修改密码"
            aria-haspopup="dialog"
            disabled={busy}
            onClick={() => setChangingPassword(true)}
          >
            <span className="avatar" aria-hidden>
              {Array.from(account.name)[0]}
            </span>
            <span className="sidebar-identity">
              <strong>{account.name}</strong>
              <small>
                {account.role === "platform_admin" ? "平台管理员" : "成员"}
              </small>
            </span>
            <SquarePen size={14} aria-hidden />
          </button>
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
      {changingPassword && (
        <SelfPasswordDialog onClose={() => setChangingPassword(false)} />
      )}
      <main className="page-content">{children}</main>
    </div>
  );
}
