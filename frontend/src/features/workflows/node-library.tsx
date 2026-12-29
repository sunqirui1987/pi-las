"use client";

/** 在画布内查看版本、编辑和发布可复用的工作节点。 */
import { Boxes } from "lucide-react";
import { useState } from "react";
import type {
  NodeStep,
  WorkNode,
  WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useNodeDraft, useNodeLibrary } from "./use-node-library";

/** 系统包装和成员共享版本可查看；草稿由创建者或管理员维护。 */
export function NodeLibrary({
  nodes,
  loading,
  error,
  onRetry,
  onRefresh,
  onClose,
}: {
  nodes: WorkNodeSummary[] | undefined;
  loading: boolean;
  error?: string;
  /** 重试读取共享节点列表。 */
  onRetry: () => void;
  /** 发布或保存新版本后同时更新画布的节点选择。 */
  onRefresh: () => void;
  /** 关闭节点库，回到原有工作流编辑状态。 */
  onClose: () => void;
}) {
  const screen = useNodeLibrary(onRefresh);
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const items = nodes?.filter((node) =>
    node.name.toLowerCase().includes(query.trim().toLowerCase()),
  );
  const operators = nodes?.filter((node) => node.system) ?? [];
  const item = screen.detail.value;

  /** 打开指定已发布版本或成员可编辑的草稿。 */
  function open(node: WorkNodeSummary, version: number) {
    screen.task.clearError();
    setCreating(false);
    screen.setSelection({ id: node.node_id, version });
  }

  return (
    <Modal title="工作节点库" wide busy={screen.task.busy} onClose={onClose}>
      <div className="workflow-actions">
        <button
          type="button"
          className="primary"
          disabled={loading || !nodes || screen.task.busy}
          onClick={() => {
            screen.task.clearError();
            screen.setSelection(null);
            setCreating(true);
          }}
        >
          创建工作节点
        </button>
      </div>
      {screen.notice && (
        <p role="status" className="workflow-notice">
          {screen.notice}
        </p>
      )}
      <CollectionPanel
        title="可复用工作节点"
        icon={Boxes}
        filters={
          <SearchField
            label="搜索工作节点"
            value={query}
            placeholder="搜索名称"
            onChange={setQuery}
          />
        }
      >
        <ResourceFeedback loading={loading} error={error} retry={onRetry} />
        {items?.length === 0 && (
          <EmptyState
            icon={Boxes}
            title={query ? "没有匹配的工作节点" : "还没有工作节点"}
            action={
              query ? (
                <button type="button" onClick={() => setQuery("")}>
                  清空搜索
                </button>
              ) : undefined
            }
          />
        )}
        {!!items?.length && (
          <div className="table-scroll">
            <table className="collection-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>类型和版本</th>
                  <th>状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {items.map((node) => (
                  <tr key={node.node_id + ":" + node.version}>
                    <td>{node.name}</td>
                    <td>
                      {node.system ? "系统包装" : "自定义"} ·{" "}
                      {node.version ? "v" + node.version : "草稿"}
                    </td>
                    <td>
                      <span className="pill">
                        {node.ready ? "可运行" : (node.blocked_by ?? "未发布")}
                      </span>
                    </td>
                    <td>
                      <div className="workflow-actions">
                        {node.version > 0 && (
                          <button
                            type="button"
                            disabled={screen.task.busy}
                            onClick={() => open(node, node.version)}
                          >
                            查看版本
                          </button>
                        )}
                        {node.editable && (
                          <button
                            type="button"
                            disabled={screen.task.busy}
                            onClick={() => open(node, 0)}
                          >
                            编辑草稿
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
      {screen.selection && <ResourceFeedback {...screen.detail} />}
      {(creating || item) && (
        <NodeEditor
          key={item ? item.node_id + ":" + item.version : "new"}
          initial={item ?? null}
          operators={operators}
          busy={screen.task.busy}
          error={screen.task.error}
          onSubmit={screen.task.run}
          onSave={screen.committed}
        />
      )}
    </Modal>
  );
}

/** 节点步骤编辑允许有序组合算子、复用参数并显式填写结果字段。 */
function NodeEditor({
  initial,
  operators,
  busy,
  error,
  onSubmit,
  onSave,
}: {
  initial: WorkNode | null;
  operators: WorkNodeSummary[];
  busy: boolean;
  error: string;
  /** 在提交完成前保持当前节点和弹窗打开。 */
  onSubmit: (operation: () => Promise<void>) => Promise<void>;
  /** 在成功事务后更新外部节点目录。 */
  onSave: (message: string) => void;
}) {
  const draft = useNodeDraft(initial, onSave, onSubmit);
  const { steps, item } = draft;
  const readonly = !!item?.version;
  const disabled = readonly || busy;

  /** 修改一个步骤的映射字段。 */
  function update(index: number, fields: Partial<NodeStep>) {
    draft.setSteps(
      steps.map((step, i) => (i === index ? { ...step, ...fields } : step)),
    );
  }

  /** 新增步骤默认读取 Episode 编号，用户可改为前步输出。 */
  function add() {
    const operator = operators.find((option) => option.ready) ?? operators[0];
    const [id, version] = operator?.node_id
      .replace(/^system:/, "")
      .split("@") ?? ["", ""];
    draft.setSteps([
      ...steps,
      {
        operator_id: id,
        version,
        source: "episode",
        output: "result_" + (steps.length + 1),
      },
    ]);
  }

  /** 按用户选择调整顺序；非法前向引用由发布校验拒绝。 */
  function move(index: number, delta: number) {
    const next = [...steps];
    [next[index], next[index + delta]] = [next[index + delta], next[index]];
    draft.setSteps(next);
  }

  return (
    <section
      className="card modal-form workflow-node-editor"
      aria-label="工作节点配置"
    >
      <h2>{readonly ? "工作节点 v" + item?.version : "工作节点草稿"}</h2>
      {item?.blocked_by && <p className="muted">{item.blocked_by}</p>}
      {error && <Feedback kind="error">{error}</Feedback>}
      <label>
        节点名称
        <input
          value={draft.name}
          maxLength={80}
          disabled={disabled}
          onChange={(event) => draft.setName(event.target.value)}
        />
      </label>
      <label>
        可配置参数（逗号分隔）
        <input
          value={draft.parameters}
          disabled={disabled}
          onChange={(event) => draft.setParameters(event.target.value)}
          placeholder="例如 name, context"
        />
      </label>
      {steps.map((step, index) => (
        <fieldset key={index} disabled={disabled}>
          <legend>步骤 {index + 1}</legend>
          <label>
            算子版本
            <select
              value={step.operator_id + "@" + step.version}
              onChange={(event) => {
                const [operator_id, version] = event.target.value.split("@");
                update(index, { operator_id, version });
              }}
            >
              <option value="@">请选择</option>
              {operators.map((operator) => (
                <option
                  key={operator.node_id}
                  value={operator.node_id.replace(/^system:/, "")}
                >
                  {operator.name} · {operator.node_id.split("@")[1]}
                  {operator.ready ? "" : "（暂不可运行）"}
                </option>
              ))}
            </select>
          </label>
          <label>
            输入来源
            <select
              value={step.source}
              onChange={(event) =>
                update(index, {
                  source: event.target.value as NodeStep["source"],
                  field: undefined,
                  text: undefined,
                })
              }
            >
              <option value="episode">Episode 编号</option>
              <option value="literal">固定文本</option>
              <option value="parameter">工作节点参数</option>
              <option value="previous">同节点前序输出</option>
            </select>
          </label>
          {step.source === "literal" && (
            <label>
              固定文本
              <input
                maxLength={80}
                value={step.text ?? ""}
                onChange={(event) =>
                  update(index, { text: event.target.value })
                }
              />
            </label>
          )}
          {(step.source === "parameter" || step.source === "previous") && (
            <label>
              输入字段
              <select
                value={step.field ?? ""}
                onChange={(event) =>
                  update(index, { field: event.target.value })
                }
              >
                <option value="">请选择字段</option>
                {(step.source === "parameter"
                  ? draft.parameters.split(/[,，]/).map((value) => value.trim())
                  : steps.slice(0, index).map((value) => value.output)
                )
                  .filter(Boolean)
                  .map((field, i) => (
                    <option key={field + ":" + i} value={field}>
                      {field}
                    </option>
                  ))}
              </select>
            </label>
          )}
          <label>
            结果字段
            <input
              value={step.output}
              onChange={(event) =>
                update(index, { output: event.target.value })
              }
            />
          </label>
          {!readonly && (
            <div className="workflow-actions">
              <button
                type="button"
                disabled={index === 0}
                onClick={() => move(index, -1)}
              >
                上移
              </button>
              <button
                type="button"
                disabled={index === steps.length - 1}
                onClick={() => move(index, 1)}
              >
                下移
              </button>
              <button
                type="button"
                onClick={() =>
                  draft.setSteps(steps.filter((_, i) => i !== index))
                }
              >
                移除步骤
              </button>
            </div>
          )}
        </fieldset>
      ))}
      <div className="workflow-actions">
        {readonly ? (
          <button type="button" onClick={draft.copy}>
            复制为新节点
          </button>
        ) : (
          <>
            <button
              type="button"
              disabled={busy || steps.length >= 8}
              onClick={add}
            >
              添加算子步骤
            </button>
            <button
              type="button"
              disabled={busy || !draft.name.trim()}
              onClick={() => draft.submit(false)}
            >
              保存节点草稿
            </button>
            <button
              type="button"
              className="primary"
              disabled={busy || !draft.name.trim() || !steps.length}
              onClick={() => draft.submit(true)}
            >
              发布工作节点
            </button>
          </>
        )}
      </div>
    </section>
  );
}
