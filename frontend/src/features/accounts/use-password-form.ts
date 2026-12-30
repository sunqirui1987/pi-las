"use client";

/** 本人修改密码和管理员设置密码共用校验，密码只在表单提交期间读取。 */
import { useRouter } from "next/navigation";
import type { FormEvent } from "react";
import { changePassword } from "../../adapters/accounts/accounts";
import { field, useTask } from "../shared/use-task";

/** 提交已确认的新密码，按业务场景读取其余表单字段。 */
export type SavePassword = (data: FormData, password: string) => Promise<void>;

/** 密码先按字符数和 UTF-8 字节数校验，再交给对应业务操作。 */
export function usePasswordForm(save: SavePassword) {
  const task = useTask();

  /** 失败保留原表单，确认密码只用于本地比较。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (task.busy) {
      return;
    }
    const data = new FormData(event.currentTarget);
    void task.run(async () => {
      const password = field(data, "password");
      if (!password.trim()) {
        throw new Error("密码不能全为空白字符");
      }
      if (
        Array.from(password).length < 12 ||
        new TextEncoder().encode(password).length > 72
      ) {
        throw new Error("密码至少 12 个字符，且不超过 72 字节");
      }
      if (password !== field(data, "confirmation")) {
        throw new Error("两次输入的密码不一致");
      }
      await save(data, password);
    });
  }

  return { busy: task.busy, error: task.error, submit };
}

/** 本人改密成功即返回登录页，避免再发一次退出请求。 */
export function useChangePassword(): SavePassword {
  const router = useRouter();

  /** 账号由后端会话确认，不发送用户编号。 */
  return async function save(data, password) {
    await changePassword(field(data, "current_password"), password);
    router.replace("/login");
  };
}
