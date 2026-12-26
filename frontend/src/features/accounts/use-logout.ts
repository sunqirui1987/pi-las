"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { logout } from "../../adapters/accounts/accounts";

/** 管理退出请求；撤销失败时允许重试，不谎报会话已结束。 */
export function useLogout() {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  /** 成功撤销后用登录页替换当前记录。 */
  async function leave() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await logout();
      router.replace("/login");
    } catch {
      setError("无法退出，请重试。");
      setBusy(false);
    }
  }

  return { busy, error, leave };
}
