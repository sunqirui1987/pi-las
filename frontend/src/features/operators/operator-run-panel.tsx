/** 普通 API 算子测试弹窗选择完整数据集和目标，并展示管理员 TEST 回执。 */
"use client";

import { Database } from "lucide-react";
import Link from "next/link";
import { useCallback, useState, type FormEvent } from "react";
import {
  isReadableDataset,
  listDatasets,
} from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import type { useOperatorRun } from "./use-operator-run";

/** 在测试未受理时显示完整数据集表单，受理后切换为状态回执。 */
export function OperatorRunPanel({
  run,
}: {
  run: ReturnType<typeof useOperatorRun>;
}) {
  if (run.runID) return <OperatorRunReceipt run={run} />;
  return <OperatorRunForm run={run} />;
}

/** 只允许选择共享可读输入和已登记的 TARGET 数据集。 */
function OperatorRunForm({ run }: { run: ReturnType<typeof useOperatorRun> }) {
  const load = useCallback(
    (signal: AbortSignal) => listDatasets("", signal),
    [],
  );
  const datasets = useResource(load);
  const [inputID, setInputID] = useState("");
  const [targetID, setTargetID] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const inputs =
    datasets.value?.items.filter((item) => isReadableDataset(item)) ?? [];
  const targets =
    datasets.value?.items.filter((item) => item.source === "TARGET") ?? [];
  const ready = Boolean(inputID && targetID && confirmed);

  /** 提交前再次核对当前确认仍绑定同一输入和输出选择。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!ready || run.busy) return;
    setConfirmed(false);
    void run.start({
      dataset_id: inputID,
      target_dataset_id: targetID,
      confirm_external: true,
    });
  }

  if (datasets.loading || datasets.error) {
    return <ResourceFeedback {...datasets} />;
  }
  if (!inputs.length) {
    return (
      <EmptyState
        icon={Database}
        title="暂无可用输入数据集"
        description="请先登记一份可读取的 LeRobot V3 数据集。"
        action={<Link href="/datasets">前往数据集</Link>}
      />
    );
  }

  return (
    <>
      <p>
        普通 API 算子会处理所选完整数据集，并将结果写入已授权的目标数据集。
        本窗口只展示当前管理员的 TEST 回执。
      </p>
      <form className="modal-form model-test-form" onSubmit={submit}>
        <label>
          输入数据集
          <select
            value={inputID}
            disabled={run.busy}
            onChange={(event) => {
              setInputID(event.currentTarget.value);
              setConfirmed(false);
            }}
          >
            <option value="">请选择输入数据集</option>
            {inputs.map((item) => (
              <option key={item.dataset_id} value={item.dataset_id}>
                {item.display_name || item.name}
              </option>
            ))}
          </select>
        </label>
        {targets.length ? (
          <label>
            输出目标数据集
            <select
              value={targetID}
              disabled={run.busy}
              onChange={(event) => {
                setTargetID(event.currentTarget.value);
                setConfirmed(false);
              }}
            >
              <option value="">请选择目标数据集</option>
              {targets.map((item) => (
                <option key={item.dataset_id} value={item.dataset_id}>
                  {item.display_name || item.name}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <p>
            暂无目标数据集，请先在<Link href="/datasets">数据集</Link>
            中创建保存目标。
          </p>
        )}
        <label className="model-test-confirm">
          <input
            type="checkbox"
            checked={confirmed}
            disabled={run.busy || !inputID || !targetID}
            onChange={(event) => setConfirmed(event.currentTarget.checked)}
          />
          确认将完整输入数据集发送给该普通 API 算子
        </label>
        {run.error && <Feedback kind="error">{run.error}</Feedback>}
        <div className="modal-actions">
          <button className="primary" disabled={!ready || run.busy}>
            {run.busy ? "正在提交…" : "运行测试"}
          </button>
        </div>
      </form>
    </>
  );
}

/** TEST 回执展示服务端状态、步骤和可用的输出引用。 */
function OperatorRunReceipt({
  run,
}: {
  run: ReturnType<typeof useOperatorRun>;
}) {
  if (run.pollError) {
    return (
      <Feedback
        kind="error"
        action={<button onClick={run.retry}>重新读取</button>}
      >
        {run.pollError}
      </Feedback>
    );
  }
  const result = run.result;
  if (!result || result.status === "QUEUED") {
    return <Feedback kind="loading">测试已受理，正在等待执行…</Feedback>;
  }
  if (result.status === "RUNNING") {
    return <Feedback kind="loading">正在处理完整数据集…</Feedback>;
  }
  if (result.status === "FAILED") {
    return (
      <Feedback
        kind="error"
        action={<button onClick={run.clear}>返回测试表单</button>}
      >
        {result.error?.message ?? "普通 API 算子测试失败。"}
      </Feedback>
    );
  }
  return (
    <>
      <div className="model-test-result" role="status">
        <strong>普通 API 算子测试已完成</strong>
        <span>TEST 回执：{result.run_id}</span>
        {result.output && (
          <>
            <span>结果数据集：{result.output.dataset_id}</span>
            <span>快照：{result.output.snapshot_id}</span>
            <span>{result.output.episode_count} 条 Episode</span>
          </>
        )}
        {result.steps.map((step) => (
          <span key={step.node_id}>
            {step.node_id}：{step.status}
          </span>
        ))}
      </div>
      <div className="modal-actions">
        <button className="primary" onClick={run.clear}>
          新建测试
        </button>
      </div>
    </>
  );
}
