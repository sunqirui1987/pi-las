import { ConsoleShell } from "../../_components/console-shell";
import { DatasetDetail } from "../../../features/datasets/dataset-detail";

/** 解析路由标识并装配数据集详情。 */
export default async function DatasetPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <ConsoleShell active="datasets">
      <DatasetDetail id={id} />
    </ConsoleShell>
  );
}
