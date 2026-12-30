"use client";

/** 管理用户列表、账号写入和操作反馈，不在状态中保存密码。 */
import { useState } from "react";
import type { Account } from "../../adapters/accounts/accounts";
import {
  createUser,
  listUsers,
  resetMemberPassword,
  setUserDisabled,
} from "../../adapters/admin/admin";
import { useResource } from "../shared/use-resource";
import { field } from "../shared/use-task";

/** 同时只编辑一个账号，关闭弹窗后释放所选目标。 */
type UserAction =
  | { kind: "create" }
  | { kind: "password"; user: Account }
  | { kind: "status"; user: Account };

/** 只有创建和启停改变列表，改密成功只提示本次操作结果。 */
export function useUserDirectory() {
  const users = useResource(listUsers);
  const [action, setAction] = useState<UserAction>();
  const [notice, setNotice] = useState("");

  /** 打开操作时清除上次成功提示。 */
  function open(next: UserAction) {
    setNotice("");
    setAction(next);
  }

  /** 销毁表单，不触发额外写入。 */
  function close() {
    setAction(undefined);
  }

  /** 角色不明确时拒绝提交，防止误选管理权限。 */
  async function add(data: FormData, password: string) {
    const role = field(data, "role");
    if (role !== "user" && role !== "platform_admin") {
      throw new Error("请选择成员或平台管理员");
    }
    const created = await createUser({
      name: field(data, "name").trim(),
      email: field(data, "email").trim(),
      role,
      password,
    });
    close();
    setNotice("已添加用户 " + created.email);
    users.refresh();
  }

  /** 仅提交目标编号和新密码，不修改对方的启停状态。 */
  async function reset(user: Account, password: string) {
    await resetMemberPassword(user.id, password);
    close();
    setNotice("已修改 " + user.email + " 的密码");
  }

  /** 启停成功后刷新用户状态，确认弹窗自行处理失败。 */
  async function toggle(user: Account) {
    await setUserDisabled(user.id, !user.disabled);
    users.refresh();
  }

  return { users, action, notice, open, close, add, reset, toggle };
}
