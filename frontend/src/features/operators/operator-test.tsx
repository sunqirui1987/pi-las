/** 在线测试装配表单、逐次外发确认和后台回执。 */
"use client";

import { Braces, Play } from "lucide-react";
import { useId, useState, type FormEvent } from "react";
import {
  operatorExample,
  type OperatorDetailData,
} from "../../adapters/operators/catalog";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import {
  draftModel,
  initialTestDraft,
  modelField,
  replaceModel,
  validateTestJSON,
} from "./operator-test-input";
import { OperatorExampleSelect } from "./operator-example-select";
import { OperatorDemo, OperatorLimits } from "./operator-demo";
import { OperatorTestMedia } from "./operator-test-media";
import { OperatorTestResult } from "./operator-test-result";
import { isPending, useOperatorRun } from "./use-operator-run";

/** 在线测试直接发起控制台运行，成员可从任务中心恢复本人回执。 */
export function OperatorTest({
  visible,
  item,
  initialTask,
}: {
  visible: boolean;
  item: OperatorDetailData;
  initialTask?: string;
}) {
  const [session, setSession] = useState({
    task: initialTask,
    sequence: 0,
    draft: undefined as string | undefined,
  });

  return (
    <section className="operator-test" aria-label="在线测试">
      <OperatorTestSession
        key={session.sequence}
        visible={visible}
        item={item}
        initialTask={session.task}
        initialDraft={session.draft}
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
  initialTask,
  initialDraft,
  onNewTask,
}: {
  visible: boolean;
  item: OperatorDetailData;
  initialTask?: string;
  initialDraft?: string;
  /** 开新任务，可携带当页草稿。 */
  onNewTask: (draft?: string) => void;
}) {
  const inputID = useId();
  const [template, setTemplate] = useState(initialDraft ? -1 : 0);
  const [edited, setDraft] = useState(initialDraft);
  const draft = edited ?? initialTestDraft(operatorExample(item, template));
  const field = modelField(item);
  const model = field ? draftModel(draft, field) : undefined;
  const blocked = Boolean(item.missing_connection);
  const [drafts, setDrafts] = useState<Record<number, string>>({});
  const [confirmation, setConfirmation] = useState<string>();
  const [inputError, setInputError] = useState("");
  const run = useOperatorRun(item.operator_id, initialTask);
  const status = run.receipt?.metadata.task_status;
  const locked = Boolean(run.task) || run.busy || run.unconfirmed;
  const demo =
    visible && !locked ? operatorExample(item, template).video_demo : undefined;
  const readyForNext = Boolean(run.task) && !isPending(run.receipt);

  /** 地址输入和 JSON 编辑区始终共用同一份待提交原文。 */
  function updateDraft(value: string) {
    setDraft(value);
    setInputError("");
    run.clearSubmitError();
  }

  /** 检查输入后逐次确认本次运行要发送的原文。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (blocked || locked || confirmation) {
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
          <header className="test-input-heading">
            <h3>测试输入</h3>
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
                {!run.unconfirmed && (
                  <button
                    className="primary"
                    type="submit"
                    disabled={blocked || run.busy}
                  >
                    <Play size={16} aria-hidden />
                    {run.busy ? "正在提交…" : "运行测试"}
                  </button>
                )}
              </div>
            )}
          </header>
          {!run.task && (inputError || run.error) && (
            <Feedback kind="error">{inputError || run.error}</Feedback>
          )}
          {run.unconfirmed && <p>尚未确认受理。重试将使用原输入和原幂等键。</p>}
          <OperatorExampleSelect
            examples={item.test_examples}
            value={template}
            previous={Boolean(initialDraft)}
            disabled={locked}
            onSelect={(next) => {
              setDrafts({ ...drafts, [template]: draft });
              const example = initialTestDraft(operatorExample(item, next));
              const fresh =
                field && model ? replaceModel(example, field, model) : example;
              setDraft(drafts[next] ?? fresh);
              setTemplate(next);
              setInputError("");
              run.clearSubmitError();
            }}
          />
          {!locked && field && (
            <label className="operator-model-field">
              <span>
                模型 ID <code>{field}</code>
              </span>
              <input
                type="text"
                autoComplete="off"
                spellCheck={false}
                placeholder={
                  model === undefined
                    ? "请先修正输入 JSON"
                    : "填写当前连接支持的模型 ID"
                }
                value={model ?? ""}
                disabled={model === undefined}
                onChange={(event) =>
                  updateDraft(replaceModel(draft, field, event.target.value))
                }
              />
            </label>
          )}
          {!locked && !blocked && (
            <OperatorTestMedia
              key={template}
              draft={draft}
              onChange={updateDraft}
            />
          )}
          <div className="operator-test-field">
            <div className="test-json-heading">
              <label htmlFor={inputID}>
                <Braces size={16} aria-hidden />
                输入 JSON
              </label>
              {!locked && (
                <button
                  type="button"
                  onClick={() =>
                    updateDraft(
                      initialTestDraft(operatorExample(item, template)),
                    )
                  }
                >
                  恢复示例
                </button>
              )}
            </div>
            <small id={inputID + "-hint"}>
              编辑请求中的 <code>data</code>。{item.input_hint}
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
              onChange={(event) => updateDraft(event.target.value)}
            />
          </div>
          <OperatorLimits item={item} compact />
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
          exampleOutput={operatorExample(item, template).example_output}
          resultView={item.result_view}
          task={run.task}
          receipt={run.receipt}
          responseJSON={run.responseJSON}
          annotationField={item.json_result_field}
          busy={run.busy}
          error={run.task ? run.error : ""}
          onRetry={run.task && run.error ? run.retryPoll : undefined}
          next={
            !blocked && run.task && (readyForNext || (initialTask && run.error))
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
      {confirmation && !blocked && (
        <Modal
          title="确认发送本次输入"
          description={item.external_data}
          onClose={() => setConfirmation(undefined)}
        >
          {field && (
            <p className="operator-confirm-model">
              本次模型 <code>{draftModel(confirmation, field)}</code>
            </p>
          )}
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
