/** 展示指定公开版本；为管理员提供原地测试弹窗。 */
"use client";

import { FileQuestion } from "lucide-react";
import Link from "next/link";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useAccount } from "../accounts/session-boundary";
import { OperatorTest } from "./operator-test";
import { OperatorApiGuide } from "./operator-api-guide";
import {
  OperatorFlow,
  OperatorParameters,
  OperatorPorts,
} from "./operator-contract";
import { lerobotDatasetPort, operatorKindLabel } from "./port-labels";
import { useOperatorVersion } from "./use-catalog";

/** 首屏显示版本、输入输出与适用的测试操作，接入文档按需展开。 */
export function OperatorDetail({
  operatorID,
  version,
  initialRun,
}: {
  operatorID: string;
  version: string;
  initialRun?: string;
}) {
  const details = useOperatorVersion(operatorID, version);
  const account = useAccount();
  const item = details.value;
  const backHref = "/operators";
  const status =
    item?.availability === "AVAILABLE" ? "可在画布使用" : "未开放工作流执行";

  return (
    <>
      <PageHeading
        title={item?.name ?? "算子详情"}
        description={
          item
            ? operatorKindLabel(item) +
              " · 版本 " +
              item.version +
              " · " +
              status
            : undefined
        }
        back={{ href: backHref, label: "返回算子广场" }}
        action={
          item && account.role === "platform_admin" ? (
            <OperatorTest
              item={item}
              initialRun={initialRun}
              onSuccess={details.refresh}
            />
          ) : undefined
        }
      />
      <ResourceFeedback {...details} />
      {item === null && (
        <div className="card">
          <EmptyState
            icon={FileQuestion}
            title="算子版本不可用"
            description="该版本不存在或当前账号不可见。"
            action={<Link href={backHref}>查看算子广场</Link>}
          />
        </div>
      )}
      {item && (
        <>
          <section className="card operator-overview" aria-label="算子概览">
            {item.description && <p>{item.description}</p>}
            <OperatorFlow item={item} />
          </section>
          {Object.values(item.inputs).some(
            (port) => port.data_type === lerobotDatasetPort,
          ) && <DatasetPreparation />}
          <details className="card operator-reference">
            <summary>端口、参数与 API 接入</summary>
            <div className="operator-reference-body">
              <p>
                算子 ID：<code>{item.operator_id}</code>
              </p>
              <OperatorPorts item={item} />
              <OperatorParameters schema={item.parameters_schema} />
              <OperatorApiGuide item={item} />
            </div>
          </details>
        </>
      )}
    </>
  );
}

/** 说明如何为测试和工作流准备真实录制。 */
function DatasetPreparation() {
  return (
    <section
      className="card operator-dataset"
      aria-labelledby="operator-dataset-title"
    >
      <h2 id="operator-dataset-title">准备数据集</h2>
      <p>准备一份 LeRobot v3 录制目录，保留原有目录结构：</p>
      <ul>
        <li>
          <code>meta/</code>：录制信息、任务表和 Episode 索引
        </li>
        <li>
          <code>data/</code>：索引引用的 Parquet 轨迹
        </li>
        <li>
          <code>videos/</code>：索引引用的 MP4 相机视频
        </li>
      </ul>
      <p>
        将录制放到已授权的存储目录，然后在「数据集」登记录制根目录。
        独立测试处理所选数据集，并按算子定义生成结果。
      </p>
      <Link href="/datasets">前往数据集</Link>
    </section>
  );
}
