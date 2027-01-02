/** 批量导入对话框展示受理计划和当前页检查点，单个录制仍进入原数据集详情。 */
import Link from "next/link";
import { useState } from "react";
import type { BatchRequest } from "../../adapters/datasets/batches";
import { Modal } from "../../components/modal";
import { Feedback } from "../../components/feedback";
import { ResourceFeedback } from "../../components/resource-feedback";
import { parseRelativeDirectory } from "./recording-directory";
import { locationLabel } from "./dataset-directory-picker";
import { useBatchOptions, useDatasetBatches } from "./use-dataset-batches";
import "./dataset-import.css";

const phases = {
  IMPORT: "登记",
  CONVERT: "转换",
  SUBMIT: "等待运行",
  POLL: "运行中",
  EXPORT: "导出",
  DONE: "完成",
};

/** 只向可读根追加相对目录，工作流与结果目录均由成员主动选择。 */
function BatchForm({
  submit,
  busy,
}: {
  /** 将本次确认的配置送入后台。 */
  submit: (input: BatchRequest) => void;
  busy: boolean;
}) {
  const { locations, flows, targets, workflow, setWorkflow, definition } =
    useBatchOptions();
  const [name, setName] = useState("");
  const [source, setSource] = useState("");
  const [folder, setFolder] = useState("");
  const [target, setTarget] = useState("");
  const root = locations.value?.items.find(
    (item) => item.connection_id === source,
  );
  const flow = definition.value;
  const parent =
    root && folder.trim() ? parseRelativeDirectory(root, folder.trim()) : root;
  const enabled = parent && name.trim() && (!workflow || flow);
  return (
    <form
      className="dataset-import-form"
      onSubmit={(event) => {
        event.preventDefault();
        if (!parent || !enabled) {
          return;
        }
        submit({
          name: name.trim(),
          root: parent,
          workflow_id: flow?.workflow_id,
          revision: flow?.revision,
          target_id: flow && target ? target : undefined,
        });
      }}
    >
      <p className="dataset-import-hint">
        每个子目录将创建一份数据集，请确保其中有一份完整录制。系统会逐个登记、转换为
        LeRobot V3，并按需运行工作流。请在处理期间保持源目录不变。
      </p>
      <fieldset className="dataset-import-fields" disabled={busy}>
        <label className="dataset-import-field">
          批次名称
          <input
            required
            maxLength={60}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <label className="dataset-import-field">
          录制源
          <select
            required
            value={source}
            onChange={(e) => setSource(e.target.value)}
          >
            <option value="">选择录制源</option>
            {locations.value?.items.map((item) => (
              <option key={item.connection_id} value={item.connection_id}>
                {locationLabel(item)}
              </option>
            ))}
          </select>
        </label>
        <ResourceFeedback {...locations} />
        {root && !parent && (
          <Feedback kind="error">请输入录制源下的有效相对路径。</Feedback>
        )}
        <label className="dataset-import-field dataset-import-full">
          父目录（相对录制源）
          <input
            value={folder}
            placeholder="留空扫描录制源下的全部直接子目录"
            onChange={(e) => setFolder(e.target.value)}
          />
        </label>
        <label className="dataset-import-field">
          导入后运行工作流（可选）
          <select
            value={workflow}
            onChange={(e) => {
              setWorkflow(e.target.value);
              setTarget("");
            }}
          >
            <option value="">仅登记与转换</option>
            {flows.value?.items.map((item) => (
              <option key={item.workflow_id} value={item.workflow_id}>
                {item.name}
              </option>
            ))}
          </select>
        </label>
        <label className="dataset-import-field">
          额外导出 LeRobot 文件
          <select
            disabled={!workflow}
            value={target}
            onChange={(e) => setTarget(e.target.value)}
          >
            <option value="">不额外导出</option>
            {targets.value?.items.map((item) => (
              <option key={item.connection_id} value={item.connection_id}>
                {locationLabel(item)}
              </option>
            ))}
          </select>
        </label>
        <ResourceFeedback {...flows} />
        {workflow && (
          <>
            <ResourceFeedback {...targets} />
            <ResourceFeedback {...definition} />
          </>
        )}
        {flow && (
          <label
            className="dataset-import-full"
            key={flow.workflow_id + flow.revision}
          >
            <input type="checkbox" required /> 确认对每份录制执行「{flow.name}
            」第 {flow.revision} 版，允许按算子声明向外部服务发送数据。
          </label>
        )}
      </fieldset>
      <button type="submit" className="primary" disabled={busy || !enabled}>
        开始导入
      </button>
    </form>
  );
}

/** 同一窗口可查看本人近期作业、翻页及恢复失败检查点。 */
export function DatasetBatches({
  onClose,
}: {
  /** 返回数据集列表并刷新已登记录制。 */
  onClose: () => void;
}) {
  const state = useDatasetBatches();
  const page = state.page.value;
  const options = state.recent.value ?? [];
  return (
    <Modal title="批量导入" wide busy={state.busy} onClose={onClose}>
      <label className="dataset-import-field">
        导入记录
        <select
          disabled={state.busy}
          value={state.id}
          onChange={(e) => state.select(e.target.value)}
        >
          <option value="">新建批次</option>
          {state.id && !options.some((item) => item.batch_id === state.id) && (
            <option value={state.id}>{page?.name ?? "读取批次…"}</option>
          )}
          {options.map((item) => (
            <option key={item.batch_id} value={item.batch_id}>
              {item.name} · {item.batch_id.slice(-6)}
            </option>
          ))}
        </select>
      </label>
      <ResourceFeedback {...state.recent} />
      {state.error && <Feedback kind="error">{state.error}</Feedback>}
      {!state.id ? (
        <BatchForm busy={state.busy} submit={state.submit} />
      ) : (
        <ResourceFeedback {...state.page} />
      )}
      {page && (
        <>
          <p aria-live="polite">
            {page.scanned ? "扫描结束" : "扫描未完成"} · 完成 {page.completed} /{" "}
            {page.total} · 失败 {page.failed} · {page.episodes.toLocaleString()}{" "}
            条 Episode · {page.bytes.toLocaleString()} 字节
          </p>
          {page.scan_failure && (
            <Feedback
              kind="error"
              action={
                <button
                  type="button"
                  disabled={state.busy}
                  onClick={() => state.submit(0)}
                >
                  重试扫描
                </button>
              }
            >
              目录扫描失败（{page.scan_failure}）
            </Feedback>
          )}
          {page.scanned && page.total === 0 && (
            <p>没有找到子目录，请检查所选父目录。</p>
          )}
          <label>
            <input
              type="checkbox"
              checked={state.failedOnly}
              onChange={(e) => state.filterFailures(e.target.checked)}
            />{" "}
            只看失败录制
          </label>
          {state.failedOnly && !page.items.length && (
            <p>当前页没有失败录制。</p>
          )}
          <div className="dataset-batch-table">
            <table>
              <thead>
                <tr>
                  <th>录制</th>
                  <th>子目录</th>
                  <th>阶段</th>
                  <th>数据集</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {page.items.map((part) => (
                  <tr key={part.position}>
                    <td>{part.position || "目录"}</td>
                    <td>{part.folder}</td>
                    <td>
                      {phases[part.phase]} {part.failure}
                    </td>
                    <td>
                      {part.dataset_id && (
                        <Link
                          href={
                            "/datasets/" + encodeURIComponent(part.dataset_id)
                          }
                        >
                          输入
                        </Link>
                      )}{" "}
                      {part.result_id && (
                        <Link
                          href={
                            "/datasets/" + encodeURIComponent(part.result_id)
                          }
                        >
                          结果
                        </Link>
                      )}
                    </td>
                    <td>
                      {part.failure && part.failure !== "WORKFLOW_FAILED" && (
                        <button
                          disabled={state.busy}
                          onClick={() => state.submit(part.position)}
                        >
                          重试录制 {part.position}
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="dataset-views">
            <button disabled={!state.after} onClick={state.previous}>
              上一页
            </button>
            <button disabled={!page.next} onClick={state.next}>
              下一页
            </button>
            <button onClick={state.page.refresh}>刷新进度</button>
          </div>
        </>
      )}
    </Modal>
  );
}
