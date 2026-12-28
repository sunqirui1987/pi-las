/** 运行面板使用可分享给自己的回执地址与共享数据集结果地址。 */
import { ListChecks } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import type {
  Run,
  RunStatus,
  Workflow,
} from "../../adapters/workflows/workflows";
import { CollectionPanel } from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useRunPanel } from "./use-run-panel";

/** 持久化状态显示为一致的中文短标签。 */
const statusText: Record<RunStatus, string> = {
  PENDING: "排队中",
  RUNNING: "运行中",
  COMPLETED: "成功",
  FAILED: "失败",
};

/** 提交流程时选择精确发布版本和已经登记的输入数据集。 */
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
  const [dataset, setDataset] = useState("");
  const [version, setVersion] = useState(flow.latest_version);
  const canRun = flow.execution_enabled && flow.latest_version > 0;
  const screen = useRunPanel(flow.workflow_id, run, onSelect, canRun);
  const entries =
    screen.inputs.value?.items.filter((item) => item.source === "KODO") ?? [];
  return (
    <>
      <PageHeading
        title={flow.name + " · 运行记录"}
        description="查看你发起的运行、每个 Episode 的步骤状态和结果数据集。"
        back={{
          href: "/workflows/" + flow.workflow_id,
          label: "返回工作流画布",
        }}
      />
      {!canRun && (
        <p className="muted">
          {flow.latest_version
            ? "当前环境尚未开放发起工作流运行。"
            : "发布工作流版本后才能运行。"}
        </p>
      )}
      {canRun && (
        <section className="card workflow-run-form">
          <h2>发起运行</h2>
          <ResourceFeedback {...screen.inputs} />
          <form
            className="workflow-actions"
            onSubmit={(event) => {
              event.preventDefault();
              void screen.submit({ version, dataset_id: dataset });
            }}
          >
            <label>
              发布版本
              <select
                value={version}
                onChange={(event) => setVersion(Number(event.target.value))}
              >
                {Array.from(
                  { length: flow.latest_version },
                  (_, index) => flow.latest_version - index,
                ).map((value) => (
                  <option key={value} value={value}>
                    v{value}
                  </option>
                ))}
              </select>
            </label>
            <label>
              输入数据集
              <select
                value={dataset}
                onChange={(event) => setDataset(event.target.value)}
              >
                <option value="">选择数据集</option>
                {entries.map((item) => (
                  <option key={item.dataset_id} value={item.dataset_id}>
                    {item.display_name ?? item.name}
                    {item.is_result ? "（工作流结果）" : ""}
                  </option>
                ))}
              </select>
            </label>
            <button
              className="primary"
              type="submit"
              disabled={screen.busy || !dataset}
            >
              {screen.busy ? "正在提交…" : "运行工作流"}
            </button>
          </form>
          {!screen.inputs.loading &&
            !screen.inputs.error &&
            !entries.length && (
              <p>
                需要先<Link href="/datasets">登记可读取的数据集</Link>。
              </p>
            )}
          {screen.error && <Feedback kind="error">{screen.error}</Feedback>}
        </section>
      )}
      <CollectionPanel
        title="我的运行"
        icon={ListChecks}
        filters={
          <button type="button" onClick={screen.history.refresh}>
            刷新记录
          </button>
        }
      >
        <ResourceFeedback {...screen.history} />
        {screen.history.value?.items.length === 0 && (
          <EmptyState icon={ListChecks} title="还没有运行记录" />
        )}
        {!!screen.history.value?.items.length && (
          <div className="table-scroll">
            <table className="collection-table">
              <thead>
                <tr>
                  <th>发起时间</th>
                  <th>版本</th>
                  <th>状态</th>
                  <th>结果</th>
                </tr>
              </thead>
              <tbody>
                {screen.history.value.items.map((item) => (
                  <tr key={item.run_id}>
                    <td>
                      <button
                        type="button"
                        aria-pressed={run === item.run_id}
                        onClick={() => onSelect(item.run_id)}
                      >
                        {new Date(item.started_at).toLocaleString()}
                      </button>
                    </td>
                    <td>v{item.version}</td>
                    <td>
                      <span className="pill">{statusText[item.status]}</span>
                    </td>
                    <td>
                      {item.result_dataset_id ? (
                        <Link href={"/datasets/" + item.result_dataset_id}>
                          查看结果数据集
                        </Link>
                      ) : (
                        "—"
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
      {run && <ResourceFeedback {...screen.detail} />}
      {screen.detail.value && (
        <RunDetails
          run={screen.detail.value}
          onRefresh={screen.detail.refresh}
        />
      )}
    </>
  );
}

/** 展示所选运行的原数据集、结果链接以及每个算子检查点。 */
function RunDetails({
  run,
  onRefresh,
}: {
  run: Run;
  /** 查询当前运行的下一份回执。 */ onRefresh: () => void;
}) {
  const done =
    run.steps?.filter((step) => step.status === "COMPLETED").length ?? 0;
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
        <span className="pill">{statusText[run.status]}</span>
        <span>
          {done} / {run.steps?.length ?? 0} 步完成
        </span>
        <Link href={"/datasets/" + run.input_dataset_id}>查看输入数据集</Link>
        {run.result_dataset_id && (
          <Link href={"/datasets/" + run.result_dataset_id}>打开结果</Link>
        )}
        {run.code && <span role="status">失败原因：{run.code}</span>}
      </div>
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
                  <td>
                    {step.operator_id}@{step.version}
                  </td>
                  <td>
                    {statusText[step.status]}
                    {step.code && " · " + step.code}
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
