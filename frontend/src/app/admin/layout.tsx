import type { ReactNode } from "react";
import { ConsoleShell } from "../_components/console-shell";
import { AdminLinks } from "./admin-links";
import "./admin.css";

/** 管理员入口下共享二级菜单。 */
export default function AdminLayout({ children }: { children: ReactNode }) {
  return (
    <ConsoleShell active="admin">
      <AdminLinks />
      {children}
    </ConsoleShell>
  );
}
