/** 装配独立的版本详情，与广场复用工作台与样式。 */
import { operatorRunFromQuery } from "../../../../../adapters/admin/operator-runs";
import { ConsoleShell } from "../../../../_components/console-shell";
import { OperatorDetail } from "../../../../../features/operators/operator-detail";
import "../../../operators.css";

/** URL 固定算子 ID 和版本，刷新或分享链接时仍访问同一版本。 */
export default async function OperatorVersionPage({
  params,
  searchParams,
}: PageProps<"/operators/[id]/versions/[version]">) {
  const { id, version } = await params;
  const { run } = await searchParams;
  return (
    <ConsoleShell active="operators">
      <OperatorDetail
        key={id + "@" + version}
        operatorID={id}
        version={version}
        initialRun={operatorRunFromQuery(run)}
      />
    </ConsoleShell>
  );
}
