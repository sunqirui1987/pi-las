"use client";

/** 独立登录页使用原生表单和站内会话，错误时保留用户已填写的内容。 */
import { ArrowLeft, Eye, EyeOff } from "lucide-react";
import Link from "next/link";
import { useState, type FormEvent } from "react";
import { Brand } from "../../components/brand";
import { Feedback } from "../../components/feedback";
import { useLogin } from "./use-login";

/** 访客可以返回产品首页，提交成功后回到获准的业务页面。 */
export function LoginScreen() {
  const { busy, error, submit } = useLogin();
  const [visible, setVisible] = useState(false);
  const PasswordIcon = visible ? EyeOff : Eye;

  /** 读取原生表单，不把密码放入全局状态。 */
  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    void submit(String(form.get("email")), String(form.get("password")));
  }

  return (
    <div className="sign-in">
      <header className="sign-in-header">
        <Link href="/" aria-label="PI-LAS 首页">
          <Brand />
        </Link>
        <Link href="/" className="sign-in-back">
          <ArrowLeft size={16} aria-hidden /> 返回首页
        </Link>
      </header>
      <main className="sign-in-main">
        <div className="sign-in-panel">
          <h1>登录工作台</h1>
          <p>使用你的 PI-LAS 账号继续</p>
          <form className="account-form" onSubmit={handleSubmit}>
            <label>
              邮箱
              <input
                name="email"
                autoComplete="username"
                type="email"
                placeholder="请输入邮箱地址"
                required
                maxLength={254}
              />
            </label>
            <div className="login-password">
              <label>
                密码
                <input
                  name="password"
                  autoComplete="current-password"
                  type={visible ? "text" : "password"}
                  required
                  maxLength={72}
                  placeholder="请输入密码"
                />
              </label>
              <button
                type="button"
                className="icon-button"
                aria-label={visible ? "隐藏密码" : "显示密码"}
                onClick={() => setVisible(!visible)}
              >
                <PasswordIcon size={17} aria-hidden />
              </button>
            </div>
            {error && <Feedback kind="error">{error}</Feedback>}
            <button type="submit" className="primary" disabled={busy}>
              {busy ? "正在登录…" : "登录"}
            </button>
          </form>
          <p className="login-hint">没有账号？请联系平台管理员获取邀请。</p>
        </div>
      </main>
    </div>
  );
}
