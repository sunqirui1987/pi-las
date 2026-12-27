/** 真实工作流运行选择一个完整输入数据集和一个结果目标。 */
import { useState } from "react";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { RunResult } from "./run-result";
import { useWorkflowDisclosure, type useWorkflowRun } from "./use-workflow-run";

/** 提交固定版本的整批运行，并清楚说明数据读取、外发和写入范围。 */
export function WorkflowRun({
  state,
  workflowID,
  latest,
  onClose,
}: {
  workflowID: string;
  state: ReturnType<typeof useWorkflowRun>;
  latest: number;
  onClose: () => void;
}) {
  const [source, setSource] = useState("");
  const [pickedTarget, setTarget] = useState("");
  const target =
    state.targets.find((item) => item.connection_id === pickedTarget)
      ?.connection_id ??
    (state.targets.length === 1 ? state.targets[0].connection_id : "");
  const [version, setVersion] = useState(String(latest));
  const [confirmed, setConfirmed] = useState(false);
  const selected = Number(version);
  const validVersion =
    Number.isInteger(selected) && selected >= 1 && selected <= latest;
  const disclosure = useWorkflowDisclosure(
    workflowID,
    validVersion ? selected : undefined,
  );
  const requiresConfirmation = Boolean(disclosure.notices?.length);
  const canSubmit =
    validVersion &&
    Boolean(
      source &&
      target &&
      disclosure.notices &&
      (!requiresConfirmation || confirmed),
    ) &&
    !state.loading &&
    !state.datasetError &&
    !state.active &&
    !state.sending;

  return (
    <Modal
      title="运行工作流"
      description="对已保存版本执行完整数据集，并把结果写入所选结果保存区。"
      busy={state.sending}
      onClose={onClose}
    >
      <form
        className="workflow-run-form"
        onSubmit={(event) => {
          event.preventDefault();
          if (!canSubmit) return;
          void state.submit({
            workflow_version: selected,
            dataset_id: source,
            result_connection_id: target,
            confirm_external: requiresConfirmation && confirmed,
          });
        }}
      >
        <label>
          工作流版本
          <input
            type="number"
            required
            min={1}
            max={latest}
            step={1}
            value={version}
            disabled={state.active || state.sending}
            onChange={(event) => {
              setVersion(event.target.value);
              setConfirmed(false);
            }}
          />
        </label>
        <label>
          输入数据集
          <select
            required
            value={source}
            disabled={state.loading || state.active || state.sending}
            onChange={(event) => {
              setSource(event.target.value);
              setConfirmed(false);
            }}
          >
            <option value="">请选择已授权数据集</option>
            {state.sources.map((item) => (
              <option key={item.dataset_id} value={item.dataset_id}>
                {item.display_name || item.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          结果保存区
          <select
            required
            value={target}
            disabled={state.loading || state.active || state.sending}
            onChange={(event) => {
              setTarget(event.target.value);
              setConfirmed(false);
            }}
          >
            <option value="">请选择结果保存区</option>
            {state.targets.map((item) => (
              <option key={item.connection_id} value={item.connection_id}>
                {item.bucket} / {item.prefix}
              </option>
            ))}
          </select>
        </label>
        {state.loading && (
          <Feedback kind="loading">正在读取数据集和结果保存区…</Feedback>
        )}
        {state.datasetError && (
          <Feedback
            kind="error"
            action={
              <button type="button" onClick={state.reloadDatasets}>
                重新读取可用位置
              </button>
            }
          >
            {state.datasetError}
          </Feedback>
        )}
        {!state.loading && !state.datasetError && !state.sources.length && (
          <p className="muted">请先登记并授权一个可读数据集。</p>
        )}
        {!state.loading && !state.datasetError && !state.targets.length && (
          <p className="muted">
            暂无可用的结果保存区，请联系管理员在存储管理中启用。
          </p>
        )}
        <div className="workflow-run-notice">
          <strong>本次数据使用范围</strong>
          <p>
            系统会固定所选输入的完整快照，按工作流顺序处理全部
            Episode，在所选结果保存区分配独立目录，成功后发布新数据集。
          </p>
        </div>
        {validVersion && !disclosure.notices && !disclosure.error && (
          <Feedback kind="loading">正在核对所选版本的数据使用范围…</Feedback>
        )}
        {disclosure.error && (
          <Feedback
            kind="error"
            action={
              <button type="button" onClick={disclosure.refresh}>
                重新读取版本
              </button>
            }
          >
            {disclosure.error}
          </Feedback>
        )}
        {requiresConfirmation && (
          <>
            <ul>
              {disclosure.notices?.map((notice) => (
                <li key={notice}>{notice}</li>
              ))}
            </ul>
            <label className="workflow-run-consent">
              <input
                type="checkbox"
                checked={confirmed}
                disabled={
                  !source ||
                  !target ||
                  !validVersion ||
                  state.active ||
                  state.sending
                }
                onChange={(event) => setConfirmed(event.target.checked)}
              />
              <span>确认运行完整输入，并允许按上述范围发送数据</span>
            </label>
          </>
        )}
        {state.submitError && (
          <Feedback kind="error">{state.submitError}</Feedback>
        )}
        <button type="submit" className="primary" disabled={!canSubmit}>
          {state.sending
            ? "正在提交…"
            : state.submitError
              ? "重试提交"
              : "开始运行"}
        </button>
      </form>
      {state.pollError && (
        <Feedback
          kind="error"
          action={
            <button type="button" onClick={state.refresh}>
              重新查询
            </button>
          }
        >
          {state.pollError}
        </Feedback>
      )}
      {state.run && <RunResult run={state.run} />}
    </Modal>
  );
}
