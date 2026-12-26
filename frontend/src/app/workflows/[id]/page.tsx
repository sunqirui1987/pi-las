import { WorkflowEditor } from "../../../features/workflows/workflow-editor";
import "../../../features/workflows/canvas.css";

/** 按路由中的工作流标识装配编辑器，切换资源时重置编辑状态。 */
export default async function WorkflowPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return <WorkflowEditor key={id} id={id} />;
}
