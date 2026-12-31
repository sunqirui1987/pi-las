/** 控制台公共入口与登录成功后可恢复的业务路径。 */
import type { Account } from "../../adapters/accounts/accounts";

/** 只允许独立的公开页面跳过工作台会话校验，不放宽子路径。 */
export function isPublicPage(pathname: string) {
  return ["/", "/login"].includes(pathname);
}

/** 所有角色登录后默认进入算子广场。 */
export function consoleHome() {
  return "/operators";
}

/** 匹配第一个路由段，识别需要平台角色的管理区。 */
export function isAdminPath(pathname: string) {
  return pathname === "/admin" || pathname.startsWith("/admin/");
}

/** 登录后只恢复当前角色可访问的同源业务路径。 */
export function loginDestination(role: Account["role"], currentURL: string) {
  const loginURL = new URL(currentURL);
  const next = loginURL.searchParams.get("next");
  const fallback = consoleHome();
  if (!next?.startsWith("/") || next.startsWith("//")) {
    return fallback;
  }
  const target = new URL(next, loginURL);
  if (target.origin !== loginURL.origin) {
    return fallback;
  }
  const section = target.pathname.split("/")[1];
  const permitted =
    (role === "platform_admin" && isAdminPath(target.pathname)) ||
    target.pathname === "/api-keys" ||
    target.pathname === "/capture-api" ||
    target.pathname === "/training-api" ||
    ["operators", "datasets", "storage", "workflows"].includes(section);
  return permitted ? target.pathname + target.search + target.hash : fallback;
}
