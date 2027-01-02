/** 工作台一级数据采集入口，复用工作台成员会话。 */
import { CaptureGuide } from "../../features/capture/capture-guide";
import { ConsoleShell } from "../_components/console-shell";
import "./capture-api.css";

/** 所有成员共用入口，设备上传使用工作台通用 Key。 */
export default function CaptureApiPage() {
  return (
    <ConsoleShell active="capture-api">
      <CaptureGuide />
    </ConsoleShell>
  );
}
