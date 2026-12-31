"use client";

/** 本人修改密码和管理员设置密码共用校验，密码只在表单提交期间读取。 */
import { useRouter } from "next/navigation";
import type { FormEvent } from "react";
import { ApiError } from "../../adapters/shared/http";
import { changePassword } from "../../adapters/accounts/accounts";
import { field, useTask } from "../shared/use-task";

/** 提交已确认的新密码，按业务场景读取其余表单字段。 */
export type SavePassword = (data: FormData, password: string) => Promise<void>;

/** 提交前检查两次输入，校验失败时将焦点移回需要修正的密码框。 */
export function usePasswordForm(save: SavePassword) {
  const task = useTask();

  /** 失败保留原表单，确认密码只用于本地比较。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (task.busy) {
      return;
    }
    const form = event.currentTarget;
    const data = new FormData(form);

    /** 只定位当前弹窗内的输入框，不保存密码。 */
    function focusField(name: string) {
      const input = form.elements.namedItem(name);
      if (input instanceof HTMLInputElement) {
        input.focus();
      }
    }
    void task.run(async () => {
      const password = field(data, "password");
      if (!password.trim()) {
        focusField("password");
        throw new Error("密码不能全为空白字符");
      }
      if (password !== field(data, "confirmation")) {
        focusField("confirmation");
        throw new Error("两次输入的密码不一致");
      }
      if (password === field(data, "current_password")) {
        focusField("password");
        throw new Error("新密码不能与当前密码相同");
      }
      try {
        await save(data, password);
      } catch (failure) {
        if (failure instanceof ApiError && failure.problem.field) {
          focusField(failure.problem.field);
        }
        if (failure instanceof TypeError) {
          throw new Error(
            "连接中断，无法确认是否保存成功，请检查网络后重新登录核对。",
          );
        }
        throw failure;
      }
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
