/** 装配登记版本详情与数据集测试。 */
import { modelTestFromQuery } from "../../../../../../adapters/admin/model-tests";
import { operatorRunFromQuery } from "../../../../../../adapters/admin/operator-runs";
import { RegisteredOperatorDetail } from "../../../../../../features/admin/registered-operator-detail";

/** 版本由路径固定，测试回执随详情链接恢复。 */
export default async function RegisteredOperatorPage({
  params,
  searchParams,
}: PageProps<"/admin/operators/[id]/versions/[version]">) {
  const { id, version } = await params;
  const { test, run } = await searchParams;
  return (
    <RegisteredOperatorDetail
      key={id + "@" + version}
      id={id}
      version={version}
      initialTest={modelTestFromQuery(test)}
      initialRun={operatorRunFromQuery(run)}
    />
  );
}
