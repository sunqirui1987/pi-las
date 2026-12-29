/** 公开产品页使用本地渲染素材，功能展示与工作台数据和执行入口隔离。 */
import { ArrowDown, ArrowUp, Database, ScanLine, Workflow } from "lucide-react";
import Image from "next/image";
import { Brand } from "../../components/brand";
import { AnnotationDemo } from "./annotation-demo";
import { WorkspaceLink } from "./workspace-link";

const features = [
  {
    icon: Database,
    title: "多视角录制",
    text: "接入 LeRobot V3 数据集，同步播放多个机位的画面，逐帧查看同一次操作。",
  },
  {
    icon: ScanLine,
    title: "动作标注",
    text: "定位每个动作的起止时间，识别交互物品，沿时间轴核对实际操作与标准流程。",
  },
  {
    icon: Workflow,
    title: "工作流编排",
    text: "在画布中连接数据集与视觉算子，逐条检查运行结果，将标注发布为新数据集。",
  },
];

/** 首屏聚焦品牌和产品定位，向下浏览平台能力与可交互的动作标注示例。 */
export function LandingScreen() {
  return (
    <div className="landing" id="overview">
      <header className="landing-header">
        <a href="#overview" aria-label="PI-LAS 首页">
          <Brand />
        </a>
        <nav aria-label="产品导航">
          <a href="#overview">首页</a>
          <a href="#platform">平台能力</a>
          <a href="#demo">标注演示</a>
        </nav>
        <WorkspaceLink />
      </header>
      <main>
        <section className="landing-hero" aria-labelledby="landing-title">
          <Image
            className="landing-portrait"
            src="/pi-las-portrait.webp"
            alt=""
            width={2160}
            height={2160}
            unoptimized
            preload
          />
          <div className="landing-copy">
            <p lang="en">Physical Intelligence</p>
            <h1 id="landing-title">
              从真实动作
              <br />
              到具身智能
            </h1>
            <div>PI-LAS 具身智能数据平台</div>
          </div>
          <a className="landing-explore" href="#platform">
            <span>
              <ArrowDown size={19} strokeWidth={1.5} aria-hidden />
            </span>
            探索平台
          </a>
        </section>
        <section
          className="landing-platform"
          id="platform"
          aria-labelledby="platform-title"
        >
          <p className="landing-label" lang="en">
            Platform
          </p>
          <h2 id="platform-title">从机器人视频到结构化数据</h2>
          <div className="landing-features">
            {features.map(({ icon: Icon, title, text }) => (
              <div key={title}>
                <Icon size={29} strokeWidth={1.4} aria-hidden />
                <h3>{title}</h3>
                <p>{text}</p>
              </div>
            ))}
          </div>
        </section>
        <section
          className="landing-demo"
          id="demo"
          aria-labelledby="demo-title"
        >
          <div>
            <p className="landing-label" lang="en">
              Action annotation
            </p>
            <h2 id="demo-title">看清抓取的每一步</h2>
            <p>
              一次搬运包含接近、夹取和放置三个动作。切换下方片段，查看夹爪与方块的相对位置。
            </p>
          </div>
          <AnnotationDemo />
        </section>
      </main>
      <footer className="landing-footer">
        <Brand />
        <a href="#overview">
          返回顶部 <ArrowUp size={15} aria-hidden />
        </a>
      </footer>
    </div>
  );
}
