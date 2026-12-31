"use client";

/** 管理登录提交与失败重试，不在状态或地址栏保存凭证。 */
import { useRouter } from "next/navigation";
import { useState } from "react";
import { login } from "../../adapters/accounts/accounts";
import { ApiError } from "../../adapters/shared/http";
import { loginDestination } from "./console-routes";

/** 登录成功后按角色恢复获准的页面，失败时保留表单供重试。 */
export function useLogin() {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  /** 只在用户提交表单时读取邮箱与密码，避免重复请求。 */
  async function submit(form: FormData) {
    if (busy) {
      return;
    }
    const email = String(form.get("email"));
    const password = String(form.get("password"));
    setBusy(true);
    setError("");
    try {
      const account = await login(email, password);
      router.replace(loginDestination(account.role, window.location.href));
    } catch (failure) {
      setError(
        failure instanceof ApiError
          ? failure.message
          : "无法确认操作结果，请刷新页面后重试。",
      );
      setBusy(false);
    }
  }

  return { busy, error, submit };
}
