/** 在线测试装配表单、逐次外发确认和后台回执。 */
"use client";

import { Play } from "lucide-react";
import { useEffect, useId, useState, type FormEvent } from "react";
import {
  operatorExample,
  type OperatorDetailData,
} from "../../adapters/operators/catalog";
import type { OperatorRunMode } from "../../adapters/operators/runs";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { initialTestDraft, validateTestJSON } from "./operator-test-input";
import { OperatorExampleSelect } from "./operator-example-select";
import { OperatorDemo, OperatorLimits } from "./operator-demo";
import { OperatorTestResult } from "./operator-test-result";
import { isPending, useOperatorRun } from "./use-operator-run";

/** 按原用途恢复已有回执；新任务使用当前普通运行资格选择入口。 */
export function OperatorTest({
  visible,
  item,
  admin,
  initialTask,
  initialMode,
  onRefresh,
}: {
  visible: boolean;
  item: OperatorDetailData;
  admin: boolean;
  initialTask?: string;
  initialMode: OperatorRunMode;
  /** 重新读取当前执行依赖的验证状态，保留已有草稿。 */
  onRefresh: () => void;
}) {
  const nextMode =
    admin && item.availability === "UNAVAILABLE" ? "test" : "run";
  const [session, setSession] = useState(() => {
    const task = admin || initialMode === "run" ? initialTask : undefined;
    return { task, sequence: 0, draft: undefined as string | undefined };
  });

  return (
    <section className="operator-test" aria-labelledby="operator-test-title">
      <h2 id="operator-test-title">在线测试</h2>
      <OperatorTestSession
        key={session.sequence}
        visible={visible}
        item={item}
        mode={session.task ? initialMode : nextMode}
        initialTask={session.task}
        initialDraft={session.draft}
        onRefresh={onRefresh}
        onNewTask={(draft) =>
          setSession({ task: undefined, sequence: session.sequence + 1, draft })
        }
      />
    </section>
  );
}

/** 编辑草稿；明确定下的请求与原回执独立于后续详情刷新。 */
function OperatorTestSession({
  visible,
  item,
  mode,
  initialTask,
  initialDraft,
  onRefresh,
  onNewTask,
}: {
  visible: boolean;
  item: OperatorDetailData;
  mode: OperatorRunMode;
  initialTask?: string;
  initialDraft?: string;
  /** 重新读取独立调用状态。 */
  onRefresh: () => void;
  /** 开新任务，可携带当页草稿。 */
  onNewTask: (draft?: string) => void;
}) {
  const inputID = useId();
  const [draft, setDraft] = useState(
    () => initialDraft ?? initialTestDraft(item),
  );
  const [template, setTemplate] = useState(initialDraft ? -1 : 0);
  const [drafts, setDrafts] = useState<Record<number, string>>({});
  const [confirmation, setConfirmation] = useState<string>();
  const [inputError, setInputError] = useState("");
  const run = useOperatorRun(mode, item.operator_id, initialTask);
  const status = run.receipt?.metadata.task_status;
  const verify = run.mode === "test";
  const needsAdmin = mode === "run" && item.availability === "UNAVAILABLE";
  const locked = Boolean(run.task) || run.busy || run.unconfirmed;
  const demo =
    visible && !locked ? operatorExample(item, template).video_demo : undefined;
  const readyForNext = Boolean(run.task) && !isPending(run.receipt);

  useEffect(() => {
    if (verify && status === "COMPLETED") {
      onRefresh();
    }
  }, [onRefresh, status, verify]);

  /** 先检查输入类型，再对独立测试的外发原文逐次确认。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (locked || confirmation || needsAdmin) {
      return;
    }
    const error = validateTestJSON(draft, item);
    setInputError(error);
    if (error) {
      return;
    }
    if (item.external_data) {
      setConfirmation(draft);
      return;
    }
    void run.submit(draft, false);
  }

  return (
    <div
      className={
        initialTask
          ? "operator-test-grid operator-test-receipt"
          : "operator-test-grid"
      }
    >
      {!initialTask && (
        <form
          className="operator-test-panel operator-task-form"
          onSubmit={submit}
        >
          <h3>测试输入</h3>
          <OperatorExampleSelect
            examples={item.test_examples}
            value={template}
            previous={Boolean(initialDraft)}
            disabled={locked}
            onSelect={(next) => {
              setDrafts({ ...drafts, [template]: draft });
              setDraft(
                drafts[next] ?? initialTestDraft(operatorExample(item, next)),
              );
              setTemplate(next);
              setInputError("");
              run.clearSubmitError();
            }}
          />
          <div className="operator-test-field">
            <label htmlFor={inputID}>输入 JSON</label>
            <small id={inputID + "-hint"}>
              编辑请求中的 <code>data</code>。{item.input_hint}
              {item.example_model_field && (
                <>
                  在 <code>{item.example_model_field}</code> 中填入模型 ID。
                </>
              )}
            </small>
            <textarea
              id={inputID}
              className="operator-test-json"
              aria-describedby={inputID + "-hint"}
              aria-invalid={Boolean(inputError)}
              rows={12}
              spellCheck={false}
              autoCapitalize="off"
              autoComplete="off"
              readOnly={locked}
              value={draft}
              onChange={(event) => {
                setDraft(event.target.value);
                setInputError("");
                run.clearSubmitError();
              }}
            />
          </div>
          <OperatorLimits item={item} compact />
          {!run.task && (inputError || run.error) && (
            <Feedback kind="error">{inputError || run.error}</Feedback>
          )}
          {run.unconfirmed && <p>尚未确认受理。重试将使用原输入和原幂等键。</p>}
          {!run.task && (
            <div className="operator-test-controls">
              {run.unconfirmed && (
                <button
                  className="primary"
                  type="button"
                  disabled={run.busy}
                  onClick={run.retrySubmit}
                >
                  {run.busy ? "正在提交…" : "重试原提交"}
                </button>
              )}
              {!run.unconfirmed && needsAdmin && (
                <>
                  <small>
                    独立调用需管理员验证。工作流可直接运行工作节点。
                  </small>
                  <button className="primary" type="button" onClick={onRefresh}>
                    刷新状态
                  </button>
                </>
              )}
              {!run.unconfirmed && !needsAdmin && (
                <button className="primary" type="submit" disabled={run.busy}>
                  <Play size={16} aria-hidden />
                  {run.busy ? "正在提交…" : "运行测试"}
                </button>
              )}
            </div>
          )}
        </form>
      )}
      {demo ? (
        <section
          className="operator-test-panel operator-demo-panel"
          aria-label="公开样片"
        >
          <h3>{demo.title}</h3>
          <p>{demo.description}提交后这里显示本次任务结果。</p>
          <OperatorDemo item={item} />
        </section>
      ) : (
        <OperatorTestResult
          resultView={item.result_view}
          task={run.task}
          receipt={run.receipt}
          responseJSON={run.responseJSON}
          annotationField={item.json_result_field}
          busy={run.busy}
          error={run.task ? run.error : ""}
          onRetry={run.task && run.error ? run.retryPoll : undefined}
          next={
            run.task && (readyForNext || (initialTask && run.error))
              ? {
                  label:
                    initialTask || status === "COMPLETED"
                      ? "新建任务"
                      : "修改输入",
                  onClick: () => {
                    run.clearReceiptLink();
                    onNewTask(initialTask ? undefined : draft);
                  },
                }
              : undefined
          }
        />
      )}
      {confirmation && (
        <Modal
          title="确认发送本次输入"
          description={item.external_data}
          onClose={() => setConfirmation(undefined)}
        >
          <div className="modal-actions">
            <button
              type="button"
              data-initial-focus
              onClick={() => setConfirmation(undefined)}
            >
              取消
            </button>
            <button
              type="button"
              className="primary"
              onClick={() => {
                setConfirmation(undefined);
                void run.submit(confirmation, true);
              }}
            >
              {item.external_action ?? "确认并运行"}
            </button>
          </div>
        </Modal>
      )}
    </div>
  );
}
