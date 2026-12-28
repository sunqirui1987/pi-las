"use client";

import { ArrowRight, LockKeyhole } from "lucide-react";
import { type FormEvent } from "react";
import { Brand } from "../../components/brand";
import { Feedback } from "../../components/feedback";
import { useLogin } from "./use-login";

/** 独立的登录入口，使用平台管理员分配的邮箱与密码。 */
export function LoginScreen() {
  const { busy, error, submit } = useLogin();

  /** 读取原生表单，不把密码放入全局状态。 */
  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    void submit(String(form.get("email")), String(form.get("password")));
  }

  return (
    <div className="login-page">
      <header className="login-header">
        <Brand />
      </header>
      <main className="login-main">
        <div className="login-card">
          <span className="feature-icon">
            <LockKeyhole size={22} aria-hidden />
          </span>
          <h1>登录 PI-LAS</h1>
          <p className="muted">使用你的账号进入工作台。</p>
          <form className="account-form" onSubmit={handleSubmit}>
            <label>
              邮箱
              <input
                name="email"
                autoComplete="username"
                type="email"
                required
                maxLength={254}
                placeholder="name@example.com"
              />
            </label>
            <label>
              密码
              <input
                name="password"
                autoComplete="current-password"
                type="password"
                required
                maxLength={72}
              />
            </label>
            {error && <Feedback kind="error">{error}</Feedback>}
            <button className="primary icon-button" disabled={busy}>
              {busy ? "正在登录…" : "登录"}
              <ArrowRight size={16} aria-hidden />
            </button>
          </form>
          <p className="login-hint">没有账号？请联系平台管理员。</p>
        </div>
      </main>
      <footer className="login-footer">PI-LAS · 独立算子工作台</footer>
    </div>
  );
}
