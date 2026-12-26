/** 工作流列表与画布共用正式运行记录。 */
import { useState } from "react";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { RunResult, runStatusLabels } from "./run-result";
import { useRunHistory } from "./use-run-history";
import { useRunStatus } from "./use-run-status";

/** 左侧选择最近运行，右侧查询并展示持久化详情。 */
export function RunHistory({
  workflow,
  onClose,
}: {
  workflow: string;
  onClose: () => void;
}) {
  const { items, error, refresh } = useRunHistory(workflow);
  const [selected, setSelected] = useState<string>();
  const detail = useRunStatus(workflow, selected);

  return (
    <Modal
      title="运行记录"
      description="查看此工作流最近创建的正式运行及结果数据集。"
      wide
      onClose={onClose}
    >
      {error && (
        <Feedback
          kind="error"
          action={<button onClick={refresh}>重试读取记录</button>}
        >
          {error}
        </Feedback>
      )}
      {!items && !error && <Feedback kind="loading">正在读取记录…</Feedback>}
      {items?.length === 0 && (
        <p className="muted">暂无运行记录。保存工作流版本后即可运行。</p>
      )}
      {items && items.length > 0 && (
        <div className="run-history">
          <ul aria-label="最近运行">
            {items.map((item) => (
              <li key={item.run_id}>
                <button
                  type="button"
                  aria-pressed={item.run_id === selected}
                  onClick={() => setSelected(item.run_id)}
                >
                  <span>
                    {item.workflow_version
                      ? "v" + item.workflow_version + " · "
                      : ""}
                    {runStatusLabels[item.status] ?? item.status}
                  </span>
                  <small>{item.run_id}</small>
                </button>
              </li>
            ))}
          </ul>
          <section className="run-history-detail" aria-label="运行详情">
            {!selected && <p className="muted">选择一条运行记录查看详情。</p>}
            {detail.loading && (
              <Feedback kind="loading">正在查询运行…</Feedback>
            )}
            {detail.error && (
              <Feedback
                kind="error"
                action={<button onClick={detail.refresh}>重新查询</button>}
              >
                {detail.error}
              </Feedback>
            )}
            {detail.run && <RunResult run={detail.run} />}
          </section>
        </div>
      )}
    </Modal>
  );
}
