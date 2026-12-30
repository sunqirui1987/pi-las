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
          <LoginPanel />
        </div>
      </main>
    </div>
  );
}

/** 先确认实例状态，再显示对应表单，避免在未初始化的实例提交普通密码。 */
function LoginPanel() {
  const { setup, busy, error, retry, submit } = useLogin();
  const [visible, setVisible] = useState(false);
  const submitLabel = setup ? "创建管理员并登录" : "登录";
  const PasswordIcon = visible ? EyeOff : Eye;

  /** 读取原生表单，不把密码放入全局状态。 */
  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void submit(new FormData(event.currentTarget));
  }

  if (setup === null) {
    if (error) {
      return (
        <Feedback kind="error" action={<button onClick={retry}>重试</button>}>
          {error}
        </Feedback>
      );
    }
    return <Feedback kind="loading">正在确认工作台状态…</Feedback>;
  }

  return (
    <>
      <h1>{setup ? "设置管理员" : "登录工作台"}</h1>
      <p>
        {setup
          ? "在七牛云「沙箱详情 → 文件系统」中，打开用户主目录下的 PI-LAS-setup.txt，复制设置码。"
          : "使用你的 PI-LAS 账号继续"}
      </p>
      <form className="account-form" onSubmit={handleSubmit} method="post">
        {setup && (
          <label>
            一次性设置码
            <input
              name="code"
              type="password"
              autoComplete="off"
              placeholder="粘贴当前沙箱的设置码"
              required
              maxLength={64}
            />
          </label>
        )}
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
              autoComplete={setup ? "new-password" : "current-password"}
              type={visible ? "text" : "password"}
              required
              maxLength={72}
              placeholder={
                setup ? "至少 12 个字符，最多 72 字节" : "请输入密码"
              }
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
        {setup && (
          <label>
            确认密码
            <input
              name="confirmation"
              type="password"
              autoComplete="new-password"
              placeholder="再次输入密码"
              required
              maxLength={72}
            />
          </label>
        )}
        {error && <Feedback kind="error">{error}</Feedback>}
        <button type="submit" className="primary" disabled={busy}>
          {busy ? "请稍候…" : submitLabel}
        </button>
      </form>
      {!setup && (
        <p className="login-hint">没有账号？请联系平台管理员添加账号。</p>
      )}
    </>
  );
}
