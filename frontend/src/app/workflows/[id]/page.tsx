/** 装配无侧栏的画布与保留工作台导航的运行记录。 */
import { ConsoleShell } from "../../_components/console-shell";
import { WorkflowPageContent } from "../../../features/workflows/workflow-editor";
import "@xyflow/react/dist/style.css";
import "../workflows.css";
import "../canvas-studio.css";

/** 新建、草稿和发布版本使用全屏画布；运行记录沿用工作台外壳。 */
export default async function WorkflowPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ version?: string; tab?: string; run?: string }>;
}) {
  const [{ id }, query] = await Promise.all([params, searchParams]);
  const history = query.tab === "runs" && id !== "new";
  const requested = Number(query.version);
  const version =
    Number.isSafeInteger(requested) && requested > 0 ? requested : 0;
  const content = (
    <WorkflowPageContent
      id={id}
      version={history ? 0 : version}
      history={history}
      run={query.run ?? ""}
    />
  );
  return history ? (
    <ConsoleShell active="workflows">{content}</ConsoleShell>
  ) : (
    content
  );
}
