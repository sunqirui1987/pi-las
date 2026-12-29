/** 装配无侧栏的画布与保留工作台导航的运行记录。 */
import { notFound } from "next/navigation";
import { ConsoleShell } from "../../_components/console-shell";
import { WorkflowPageContent } from "../../../features/workflows/workflow-editor";
import "@xyflow/react/dist/style.css";
import "../workflows.css";
import "../canvas-studio.css";

/** 编辑工作流时使用全屏画布；运行记录沿用工作台外壳。 */
export default async function WorkflowPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ tab?: string; run?: string }>;
}) {
  const [{ id }, query] = await Promise.all([params, searchParams]);
  if (!/^flow_[0-9a-f]{32}$/.test(id)) {
    notFound();
  }
  const history = query.tab === "runs";
  const content = (
    <WorkflowPageContent id={id} history={history} run={query.run ?? ""} />
  );
  return history ? (
    <ConsoleShell active="workflows">{content}</ConsoleShell>
  ) : (
    content
  );
}
