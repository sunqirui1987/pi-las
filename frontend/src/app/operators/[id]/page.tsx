/** 装配独立的算子详情，与广场复用工作台与样式。 */
import { operatorRunFromQuery } from "../../../adapters/operators/runs";
import { ConsoleShell } from "../../_components/console-shell";
import { OperatorDetail } from "../../../features/operators/operator-detail";
import "../operators.css";

/** URL 使用算子 ID，刷新时可恢复原任务回执。 */
export default async function OperatorPage({
  params,
  searchParams,
}: PageProps<"/operators/[id]">) {
  const { id } = await params;
  const { task, mode } = await searchParams;
  return (
    <ConsoleShell active="operators">
      <OperatorDetail
        key={id}
        operatorID={id}
        initialTask={operatorRunFromQuery(task)}
        initialMode={mode === "run" ? "run" : "test"}
      />
    </ConsoleShell>
  );
}
