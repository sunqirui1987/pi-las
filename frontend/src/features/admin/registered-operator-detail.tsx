/** 管理平台登记版本并提供原地数据集测试。 */
"use client";

import { useCallback } from "react";
import { getRegisteredOperator } from "../../adapters/admin/model-tests";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { ModelDatasetUsage } from "../operators/model-dataset-usage";
import { OperatorTest } from "../operators/operator-test";
import { operatorKindLabel, portLabel } from "../operators/port-labels";
import { useResource } from "../shared/use-resource";

/** 管理员查看固定版本的登记信息，并进入该版本的独立测试。 */
export function RegisteredOperatorDetail({
  id,
  version,
  initialTest,
  initialRun,
}: {
  id: string;
  version: string;
  initialTest?: string;
  initialRun?: string;
}) {
  const load = useCallback(
    (signal: AbortSignal) => getRegisteredOperator(id, version, signal),
    [id, version],
  );
  const detail = useResource(load);
  const item = detail.value?.operator;
  const isModel = item?.category === "大模型";
  const testable = Boolean(item && (!isModel || detail.value?.test_eligible));
  const status =
    item?.availability === "AVAILABLE" ? "可在画布使用" : "未开放工作流执行";
  return (
    <div className="admin-workspace">
      <PageHeading
        title={item?.name ?? "算子详情"}
        description={
          item
            ? operatorKindLabel(item) +
              " · 版本 " +
              version +
              " · " +
              status +
              " · " +
              item.operator_id
            : undefined
        }
        back={{ href: "/admin/operators", label: "返回算子管理" }}
        action={
          testable ? (
            <OperatorTest
              id={id}
              version={version}
              kind={isModel ? "model" : "http"}
              initialTest={initialTest}
              initialRun={initialRun}
              modelId={detail.value?.model_id}
              onSuccess={detail.refresh}
            />
          ) : undefined
        }
      />
      <ResourceFeedback {...detail} />
      {item && isModel && (
        <ModelDatasetUsage available={item.availability === "AVAILABLE"} />
      )}
      {item && !isModel && (
        <p>
          输入：{portLabel(item.inputs.input?.data_type ?? "")} · 输出：
          {portLabel(item.outputs.output?.data_type ?? "")}
        </p>
      )}
    </div>
  );
}
