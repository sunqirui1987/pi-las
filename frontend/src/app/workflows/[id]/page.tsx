/** 按流程编号装配全屏画布。 */
import { notFound } from "next/navigation";
import { WorkflowPageContent } from "../../../features/workflows/workflow-editor";
import "@xyflow/react/dist/style.css";
import "../../../features/datasets/dataset-preview.css";
import "../workflows.css";
import "../run-history.css";
import "../canvas-studio.css";

/** 新标签页加载已保存的画布，允许恢复本人回执。 */
export default async function WorkflowPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ run?: string }>;
}) {
  const [{ id }, query] = await Promise.all([params, searchParams]);
  if (!/^flow_[0-9a-f]{32}$/.test(id)) {
    notFound();
  }
  return <WorkflowPageContent id={id} run={query.run ?? ""} />;
}
