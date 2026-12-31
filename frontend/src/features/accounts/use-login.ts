"use client";

/** 管理登录页的首次设置、登录和失败恢复，不在状态或地址栏保存凭证。 */
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import {
  login,
  setupAdmin,
  setupStatus,
} from "../../adapters/accounts/accounts";
import { ApiError } from "../../adapters/shared/http";
import { loginDestination } from "./console-routes";

/** 登录前读取实例状态，设置完成后通过同一登录流程获取会话。 */
export function useLogin() {
  const router = useRouter();
  const [setup, setSetup] = useState<boolean | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setupStatus(controller.signal).then(
      (status) => {
        if (!controller.signal.aborted) {
          setSetup(status.required);
        }
      },
      () => {
        if (!controller.signal.aborted) {
          setError("无法读取工作台状态，请检查连接后重试。");
        }
      },
    );
    return () => controller.abort();
  }, [attempt]);

  /** 仅读取部署状态，禁止自动重放创建管理员的请求。 */
  function retry() {
    setError("");
    setAttempt((value) => value + 1);
  }

  /** 创建成功后立即切换为登录，避免网络故障导致设置码再次提交。 */
  async function submit(form: FormData) {
    if (busy || setup === null) {
      return;
    }
    const email = String(form.get("email"));
    const password = String(form.get("password"));
    if (setup && !password.trim()) {
      setError("密码不能全为空白字符");
      return;
    }
    if (setup && password !== form.get("confirmation")) {
      setError("两次输入的密码不一致。");
      return;
    }
    setBusy(true);
    setError("");
    let created = false;
    try {
      if (setup) {
        await setupAdmin(String(form.get("code")).trim(), email, password);
        created = true;
        setSetup(false);
      }
      const account = await login(email, password);
      router.replace(loginDestination(account.role, window.location.href));
    } catch (failure) {
      if (setup && failure instanceof ApiError && failure.status === 409) {
        setSetup(false);
      }
      if (created) {
        setError("管理员已创建，自动登录失败，请使用刚设置的账号登录。");
        setBusy(false);
        return;
      }
      setError(
        failure instanceof ApiError
          ? failure.message
          : "无法确认操作结果，请刷新页面后重试。",
      );
      setBusy(false);
    }
  }

  return { setup, busy, error, retry, submit };
}
