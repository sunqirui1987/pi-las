/** 装配工作流目录。 */
import { Suspense } from "react";
import { ConsoleShell } from "../_components/console-shell";
import { WorkflowList } from "../../features/workflows/workflow-list";
import "./workflows.css";
import "./workflow-library.css";
import "./run-history.css";

/** 共享工作流目录页。 */
export default function WorkflowsPage() {
  return (
    <ConsoleShell active="workflows">
      <Suspense>
        <WorkflowList />
      </Suspense>
    </ConsoleShell>
  );
}
