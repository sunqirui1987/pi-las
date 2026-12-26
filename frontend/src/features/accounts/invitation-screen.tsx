"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { acceptInvitation } from "../../adapters/accounts/accounts";
import { Brand } from "../../components/brand";
import { Feedback } from "../../components/feedback";
import { field, useTask } from "../shared/use-task";

/** 读取邀请片段后立即从地址栏移除，不将令牌交给路由或浏览器存储。 */
export function InvitationScreen() {
  const router = useRouter();
  const token = useRef("");
  const [ready, setReady] = useState<boolean>();
  const task = useTask();

  useEffect(() => {
    if (!token.current && window.location.hash) {
      token.current = window.location.hash.slice(1);
      window.history.replaceState(null, "", window.location.pathname);
    }
    setReady(/^[0-9a-f]{64}$/.test(token.current));
  }, []);

  /** 一次提交只兑换当前邀请，失败时用户可修正表单后重试。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    void task.run(async () => {
      await acceptInvitation(
        token.current,
        field(data, "name"),
        field(data, "password"),
      );
      token.current = "";
      router.replace("/login");
    });
  }

  return (
    <div className="login-page">
      <header className="login-header">
        <Brand />
      </header>
      <main className="login-main">
        <div className="login-card">
          <h1>接受邀请</h1>
          {ready === undefined && (
            <Feedback kind="loading">正在读取邀请…</Feedback>
          )}
          {ready === false && (
            <Feedback kind="error">邀请链接无效，请联系平台管理员。</Feedback>
          )}
          {ready && (
            <form className="account-form" onSubmit={submit}>
              <label>
                姓名
                <input
                  name="name"
                  required
                  maxLength={80}
                  autoComplete="name"
                />
              </label>
              <label>
                密码
                <input
                  name="password"
                  required
                  minLength={12}
                  maxLength={72}
                  type="password"
                  autoComplete="new-password"
                />
              </label>
              {task.error && <Feedback kind="error">{task.error}</Feedback>}
              <button className="primary" disabled={task.busy}>
                加入工作台
              </button>
            </form>
          )}
          <Link href="/login">返回登录</Link>
        </div>
      </main>
    </div>
  );
}
