import { ConsoleShell } from "../_components/console-shell";
import { DatasetList } from "../../features/datasets/dataset-list";

/** 装配个人数据集列表。 */
export default function DatasetsPage() {
  return (
    <ConsoleShell active="datasets">
      <DatasetList />
    </ConsoleShell>
  );
}
