"use client";

/** 首页只查询本人的会话，访客和查询失败时均保留独立登录入口。 */
import { ArrowUpRight } from "lucide-react";
import Link from "next/link";
import { currentAccount } from "../../adapters/accounts/accounts";
import { useResource } from "../shared/use-resource";
import { consoleHome } from "./console-routes";

/** 已有会话的成员可从首页返回工作台，目标页面仍会独立校验身份。 */
export function WorkspaceLink() {
  const { value: account } = useResource(currentAccount);
  return (
    <Link className="landing-access" href={account ? consoleHome() : "/login"}>
      {account ? "进入工作台" : "登录"}
      <ArrowUpRight size={16} strokeWidth={1.7} aria-hidden />
    </Link>
  );
}
