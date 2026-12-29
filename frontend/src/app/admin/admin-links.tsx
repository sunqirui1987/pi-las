"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

/** 管理区二级菜单随所处路由更新当前位置。 */
export function AdminLinks() {
  const pathname = usePathname();
  const links = [
    ["/admin", "成员管理"],
    ["/admin/model-connection", "大模型配置"],
    ["/admin/las-connection", "火山数据湖"],
    ["/admin/storage", "存储管理"],
  ];
  return (
    <nav className="section-links" aria-label="管理员菜单">
      {links.map(([href, label]) => (
        <Link
          key={href}
          href={href}
          aria-current={
            pathname === href ||
            (href !== "/admin" && pathname.startsWith(href + "/"))
              ? "page"
              : undefined
          }
        >
          {label}
        </Link>
      ))}
    </nav>
  );
}
