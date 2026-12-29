/** 根地址直接渲染公开产品介绍，站内会话只影响右上角入口。 */
import { LandingScreen } from "../features/accounts/landing-screen";
import "./landing.css";

/** 在工作台外展示产品首页。 */
export default function HomePage() {
  return <LandingScreen />;
}
