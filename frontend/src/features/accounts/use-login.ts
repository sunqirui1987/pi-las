"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { login } from "../../adapters/accounts/accounts";
import { ApiError } from "../../adapters/shared/http";

import { loginDestination } from "./console-routes";

/** 管理登录提交与错误；密码不写入持久化状态。 */
export function useLogin() {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  /** 服务端已设置 Cookie 才进入对应业务区；失败时保留邮箱便于修正。 */
  async function submit(email: string, password: string) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const account = await login(email, password);
      router.replace(loginDestination(account.role, window.location.href));
    } catch (failure) {
      setError(
        failure instanceof ApiError
          ? failure.message
          : "无法登录，请检查服务连接后重试。",
      );
      setBusy(false);
    }
  }

  return { busy, error, submit };
}
