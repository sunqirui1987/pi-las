/** 独立登录路由只装配账号表单，登录成功后按会话角色校验目标地址。 */
import type { Metadata } from "next";
import { LoginScreen } from "../../features/accounts/login-screen";
import "./login.css";

export const metadata: Metadata = { title: "登录 · PI-LAS" };

/** 首页来访、受保护页面回跳与邀请兑换都使用同一表单。 */
export default function LoginPage() {
  return <LoginScreen />;
}
