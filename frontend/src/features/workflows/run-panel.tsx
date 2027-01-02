/** 目录与画布共用两层原生弹窗，关闭详情后保留记录列表的位置和焦点。 */
import { ChevronRight, History, RefreshCw } from "lucide-react";
import type { Run } from "../../adapters/workflows/workflows";
import { EmptyState } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { RunDetails } from "./run-details";
import { RunStatusLabel, RunTime } from "./run-fields";
import { runModeText } from "./run-status";
import { useRunHistory } from "./use-workflow-run";

/** 仅概括可查看的结果，数据集删除提示留在详情中。 */
function outcome(run: Run) {
  if (run.result_dataset_id) {
    return "已生成结果数据集";
  }
  if (run.status === "COMPLETED") {
    return "节点结果";
  }
  if (run.status === "FAILED") {
    return "查看失败原因";
  }
  return "查看进度";
}

/** 手动刷新只查询当前弹窗对应的本人回执。 */
function RefreshButton({
  onClick,
}: {
  /** 重新读取当前记录或详情。 */
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      className="icon-button run-refresh"
      aria-label="刷新"
      title="刷新"
      onClick={onClick}
    >
      <RefreshCw size={16} aria-hidden />
    </button>
  );
}

/** 任务中心深链允许直接读取已删除流程的本人详情，不依赖当前定义仍可编辑。 */
export function RunHistory({
  workflowID,
  name,
  run,
  onClose,
  onSelect,
  onNavigate,
}: {
  workflowID: string;
  name?: string;
  run: string;
  /** 关闭记录列表，返回原来的目录或画布。 */
  onClose: () => void;
  /** 空编号关闭详情，其余编号仅查原回执。 */
  onSelect: (id: string) => void;
  /** 离开画布前保护尚未保存的改动。 */
  onNavigate?: (event: { preventDefault: () => void }) => void;
}) {
  const { history, detail } = useRunHistory(workflowID, run);
  const items = history.value?.items ?? [];
  return (
    <>
      <Modal
        title="运行结果"
        description={name}
        className="workflow-history-modal"
        headerAction={<RefreshButton onClick={history.refresh} />}
        onClose={onClose}
      >
        <ResourceFeedback {...history} />
        {history.value && !items.length && (
          <EmptyState
            icon={History}
            title="还没有运行记录"
            description="在画布中选择输入数据集，运行节点或整个工作流后可在这里查看结果。"
          />
        )}
        {!!items.length && (
          <div className="run-records" role="group" aria-label="我的运行">
            {items.map((item) => (
              <button
                key={item.run_id}
                type="button"
                aria-haspopup="dialog"
                onClick={() => onSelect(item.run_id)}
              >
                <span>
                  <strong>{runModeText[item.mode]}</strong>
                  <RunTime value={item.started_at} />
                </span>
                <RunStatusLabel status={item.status} />
                {!item.result_dataset_deleted && (
                  <span className="run-outcome">{outcome(item)}</span>
                )}
                <ChevronRight size={16} aria-hidden />
              </button>
            ))}
          </div>
        )}
      </Modal>
      {run && (
        <Modal
          title="运行详情"
          className="workflow-detail-modal"
          headerAction={<RefreshButton onClick={detail.refresh} />}
          onClose={() => {
            onSelect("");
            history.refresh();
          }}
        >
          <ResourceFeedback {...detail} />
          {detail.hidden && <p>这条运行记录已从任务中心移除。</p>}
          {detail.value && (
            <RunDetails key={run} run={detail.value} onNavigate={onNavigate} />
          )}
        </Modal>
      )}
    </>
  );
}
