/** 运行面板使用可分享给自己的回执地址与共享数据集结果地址。 */
import { workflowFailure } from "../../adapters/workflows/failure";
import { ListChecks } from "lucide-react";
import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import {
  listRuns,
  type Run,
  type Workflow,
} from "../../adapters/workflows/workflows";
import { CollectionPanel } from "../../components/collection-panel";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import {
  runStatusText,
  runModeText,
  stepResultStatus,
  summarizeRun,
} from "./run-status";
import { NodeResults } from "./node-results";
import { useResource } from "../shared/use-resource";
import { useRunReceipt } from "./use-workflow-run";

/** 展示本人运行结果，发起新运行回到画布选输入。 */
export function RunPanel({
  flow,
  run,
  onSelect,
}: {
  flow: Workflow;
  run: string;
  /** 在地址中记录所选运行。 */
  onSelect: (id: string) => void;
}) {
  const id = flow.workflow_id;
  return (
    <>
      <PageHeading
        title={flow.name + " · 运行结果"}
        description="查看你发起的运行、每个 Episode 的步骤状态和结果数据集。"
        action={
          <Link
            href={
              "/workflows/" +
              id +
              (run ? "?run=" + encodeURIComponent(run) : "")
            }
          >
            返回画布
          </Link>
        }
        back={{
          href: "/workflows",
          label: "返回工作流列表",
        }}
      />
      <RunHistory workflowID={id} run={run} onSelect={onSelect} />
    </>
  );
}

/** 页面和画布弹窗共用本人运行列表与详情，容器决定如何保留选中记录。 */
export function RunHistory({
  workflowID,
  run,
  onSelect,
  onNavigate,
}: {
  workflowID: string;
  run: string;
  /** 画布可以保护尚未保存的改动。 */
  onNavigate?: (event: { preventDefault: () => void }) => void;
  /** 打开一条本人运行记录。 */
  onSelect: (id: string) => void;
}) {
  const loadHistory = useCallback(
    (signal: AbortSignal) => listRuns(workflowID, signal),
    [workflowID],
  );
  const history = useResource(loadHistory);
  const detail = useRunReceipt(workflowID, run);
  const status = detail.value?.status;
  const refresh = history.refresh;
  useEffect(() => {
    if (status === "COMPLETED" || status === "FAILED") refresh();
  }, [refresh, run, status]);
  return (
    <>
      <CollectionPanel
        title="运行结果列表"
        icon={ListChecks}
        filters={
          <button type="button" onClick={history.refresh}>
            刷新记录
          </button>
        }
      >
        <ResourceFeedback {...history} />
        {history.value?.items.length === 0 && (
          <EmptyState icon={ListChecks} title="还没有运行记录" />
        )}
        {!!history.value?.items.length && (
          <div className="table-scroll">
            <table className="collection-table">
              <thead>
                <tr>
                  <th>发起时间</th>
                  <th>运行范围</th>
                  <th>状态</th>
                  <th>结果</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {history.value.items.map((item) => (
                  <tr key={item.run_id}>
                    <td>{new Date(item.started_at).toLocaleString()}</td>
                    <td>{runModeText[item.mode]}</td>
                    <td>
                      <span className="pill">{runStatusText[item.status]}</span>
                    </td>
                    <td>
                      {item.result_dataset_id ? (
                        <Link
                          href={"/datasets/" + item.result_dataset_id}
                          onNavigate={onNavigate}
                        >
                          查看结果数据集
                        </Link>
                      ) : item.result_dataset_deleted ? (
                        "结果数据集已删除"
                      ) : item.code ? (
                        workflowFailure(item.code)
                      ) : item.status === "COMPLETED" && item.mode !== "all" ? (
                        "节点结果"
                      ) : (
                        "—"
                      )}
                    </td>
                    <td>
                      <button
                        type="button"
                        aria-pressed={run === item.run_id}
                        onClick={() => onSelect(item.run_id)}
                      >
                        查看详情
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
      {run && <ResourceFeedback {...detail} />}
      {detail.value && (
        <RunDetails
          key={detail.value.run_id}
          run={detail.value}
          onRefresh={detail.refresh}
          onNavigate={onNavigate}
        />
      )}
    </>
  );
}

/** 展示所选运行的原数据集、结果链接以及每个算子检查点。 */
function RunDetails({
  run,
  onRefresh,
  onNavigate,
}: {
  run: Run;
  /** 查询当前运行的下一份回执。 */
  onRefresh: () => void;
  /** 画布可以保护尚未保存的改动。 */
  onNavigate?: (event: { preventDefault: () => void }) => void;
}) {
  const { done, focus } = summarizeRun(run);
  const [chosenNode, setChosenNode] = useState("");
  const nodeOptions = run.layout?.nodes ?? [];
  const nodeID =
    chosenNode || focus?.node_id || run.target_node_id || nodeOptions[0]?.id;
  return (
    <CollectionPanel
      title="运行详情"
      icon={ListChecks}
      filters={
        <button type="button" onClick={onRefresh}>
          刷新状态
        </button>
      }
    >
      <div className="workflow-run-summary">
        <span className="pill">{runStatusText[run.status]}</span>
        <span>{runModeText[run.mode]}</span>
        <span>
          {run.steps?.length
            ? done + " / " + run.steps.length + " 步完成"
            : "输入直连输出"}
        </span>
        <Link
          href={"/datasets/" + run.input_dataset_id}
          onNavigate={onNavigate}
        >
          查看输入数据集
        </Link>
        {run.result_dataset_id && (
          <Link
            href={"/datasets/" + run.result_dataset_id}
            onNavigate={onNavigate}
          >
            打开结果
          </Link>
        )}
        {run.result_dataset_deleted && <span>结果数据集已删除</span>}
        {run.code && (
          <span role="status">{workflowFailure(run.code, true)}</span>
        )}
      </div>
      {nodeID && (
        <div className="workflow-run-node">
          <label>
            工作节点（运行时布局）
            <select
              value={nodeID}
              onChange={(event) => setChosenNode(event.target.value)}
            >
              {nodeOptions.map((node, index) => (
                <option value={node.id} key={node.id}>
                  {index + 1}. {node.name} · v{node.version}
                </option>
              ))}
            </select>
          </label>
          <NodeResults key={nodeID} run={run} nodeID={nodeID} />
        </div>
      )}
      {!!run.steps?.length && (
        <div className="table-scroll">
          <table className="collection-table">
            <thead>
              <tr>
                <th>工作节点</th>
                <th>Episode</th>
                <th>算子</th>
                <th>状态</th>
              </tr>
            </thead>
            <tbody>
              {run.steps.map((step) => (
                <tr key={step.position}>
                  <td>{step.node_name}</td>
                  <td>{step.episode}</td>
                  <td>{step.operator_id}</td>
                  <td>
                    {stepResultStatus(step, run)}
                    {step.code && " · " + workflowFailure(step.code)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </CollectionPanel>
  );
}
