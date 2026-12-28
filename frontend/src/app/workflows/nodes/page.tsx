/** 装配共享工作节点库。 */
import { ConsoleShell } from "../../_components/console-shell";
import { NodeLibrary } from "../../../features/workflows/node-library";
import "../workflows.css";

/** 成员可浏览系统包装和发布自定义工作节点。 */
export default function WorkNodesPage() {
  return (
    <ConsoleShell active="workflows">
      <NodeLibrary />
    </ConsoleShell>
  );
}
