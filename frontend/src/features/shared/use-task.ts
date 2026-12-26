"use client";
import { useState } from "react";

/** 管理提交状态和可展示错误；提交失败由用户决定是否重试。 */
export function useTask() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  /** 在一次业务操作期间禁用相关提交控件。 */
  async function run(operation: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await operation();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "请求失败，请重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  /** 打开新表单时清除上次关闭的操作错误。 */
  function clearError() {
    setError("");
  }
  return { busy, error, run, clearError };
}

/** 从受控范围的表单取字符串，不保存密码到浏览器存储。 */
export function field(data: FormData, name: string) {
  return String(data.get(name) ?? "");
}
