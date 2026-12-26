import { ConsoleShell } from "../_components/console-shell";
import { WorkflowList } from "../../features/workflows/workflow-list";

/** 工作流入口只装配个人页面框架和列表模块。 */
export default function WorkflowsPage() {
  return (
    <ConsoleShell active="workflows">
      <WorkflowList />
    </ConsoleShell>
  );
}
