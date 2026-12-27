/** 算子测试弹窗选择完整数据集和目标，并展示管理员 TEST 回执。 */
"use client";

import { Database } from "lucide-react";
import Link from "next/link";
import { useCallback, useState, type FormEvent } from "react";
import type { OperatorRunInput } from "../../adapters/admin/operator-runs";
import {
  isReadableDataset,
  listDatasets,
  listResultLocations,
} from "../../adapters/datasets/datasets";
import type { Operator } from "../../adapters/operators/catalog";
import type { ApiProblem } from "../../adapters/shared/http";
import { EmptyState, Feedback } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import {
  OperatorRunReceipt,
  TestProblem,
  type TestReceiptState,
} from "./operator-run-receipt";
import { OperatorParameter } from "./operator-parameter";

/** 表单只接收提交状态及动作；轮询由回执管理。 */
interface TestSubmissionState {
  busy: boolean;
  submitError?: ApiProblem;
  /** 提交一次已确认的测试选择。 */
  start(input: OperatorRunInput): Promise<void>;
}

/** 在测试未受理时显示完整数据集表单，受理后切换为状态回执。 */
export function OperatorRunPanel({
  item,
  run,
}: {
  item: Operator;
  run: TestSubmissionState & TestReceiptState;
}) {
  if (run.runID) return <OperatorRunReceipt run={run} />;
  return <OperatorRunForm item={item} run={run} />;
}

/** 只允许选择共享可读输入和获准的结果保存区。 */
function OperatorRunForm({
  item,
  run,
}: {
  item: Operator;
  run: TestSubmissionState;
}) {
  const load = useCallback(
    (signal: AbortSignal) => listDatasets("", signal),
    [],
  );
  const datasets = useResource(load);
  const locations = useResource(listResultLocations);
  const [inputID, setInputID] = useState("");
  const [targetID, setTargetID] = useState("");
  const [parameters, setParameters] = useState<Record<string, unknown>>({});
  const [confirmed, setConfirmed] = useState(false);
  const inputs =
    datasets.value?.items.filter((item) => isReadableDataset(item)) ?? [];
  const targets = locations.value?.items ?? [];
  const fields = Object.entries(item.parameters_schema.properties ?? {});
  const required = item.parameters_schema.required ?? [];
  const ready =
    Boolean(inputID && targetID && (!item.external_data || confirmed)) &&
    required.every(
      (name) => parameters[name] !== undefined && parameters[name] !== "",
    );

  /** 修改参数后撤销原来的外发确认。 */
  function changeParameter(name: string, value: unknown) {
    const next = { ...parameters };
    if (value === undefined) delete next[name];
    else next[name] = value;
    setParameters(next);
    setConfirmed(false);
  }

  /** 提交前再次核对当前确认仍绑定同一输入和输出选择。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!ready || run.busy) return;
    setConfirmed(false);
    void run.start({
      dataset_id: inputID,
      result_connection_id: targetID,
      confirm_external: confirmed,
      parameters,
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
        description="请先登记符合输入端口要求的数据集。"
        action={<Link href="/datasets">前往数据集</Link>}
      />
    );
  }

  if (locations.loading || locations.error) {
    return <ResourceFeedback {...locations} />;
  }

  return (
    <>
      <p className="muted">测试产物仅写入所选结果区。</p>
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
            结果保存区
            <select
              value={targetID}
              disabled={run.busy}
              onChange={(event) => {
                setTargetID(event.currentTarget.value);
                setConfirmed(false);
              }}
            >
              <option value="">请选择结果保存区</option>
              {targets.map((item) => (
                <option key={item.connection_id} value={item.connection_id}>
                  {item.bucket}/{item.prefix}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <p>
            暂无结果保存区，请先在<Link href="/admin/storage">存储管理</Link>
            中配置。
          </p>
        )}
        {fields.length > 0 && (
          <fieldset className="model-test-parameters" disabled={run.busy}>
            <legend>算子参数</legend>
            <div className="model-test-parameter-fields">
              {fields.map(([name, spec]) => (
                <OperatorParameter
                  key={name}
                  name={name}
                  spec={spec}
                  value={parameters[name]}
                  required={required.includes(name)}
                  onChange={(value) => changeParameter(name, value)}
                />
              ))}
            </div>
          </fieldset>
        )}
        {item.external_data && (
          <div className="model-test-disclosure">
            <p id="model-test-external-data">{item.external_data}</p>
            <label className="model-test-confirm">
              <input
                type="checkbox"
                aria-describedby="model-test-external-data"
                checked={confirmed}
                disabled={run.busy || !inputID || !targetID}
                onChange={(event) => setConfirmed(event.currentTarget.checked)}
              />
              确认本次测试按上述说明发送数据
            </label>
          </div>
        )}
        {run.submitError && (
          <Feedback kind="error">
            <TestProblem title="未收到测试受理回执" problem={run.submitError} />
          </Feedback>
        )}
        <div className="modal-actions">
          <button className="primary" disabled={!ready || run.busy}>
            {run.busy ? "正在提交…" : "运行测试"}
          </button>
        </div>
      </form>
    </>
  );
}
