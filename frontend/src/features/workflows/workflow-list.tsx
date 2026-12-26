/** 工作流列表提供空白草稿创建和现有流程的管理入口。 */
"use client";

import Link from "next/link";
import { Plus, Workflow } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { CollectionPanel } from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { EmptyState, Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { PageHeading } from "../../components/page-heading";
import { RunHistory } from "./run-history";
import { useWorkflowList } from "./use-workflow-list";
import { WorkflowSettingsDialog } from "./workflow-settings-dialog";

/** 记录操作方式与选中行，名称相同的工作流仍以 ID 区分。 */
type WorkflowAction = {
  type: "configure" | "delete" | "history";
  id: string;
  name: string;
};

/** 展示共享工作流和正式运行记录，引导用户创建草稿。 */
export function WorkflowList() {
  const {
    items,
    loading,
    error,
    retry,
    create,
    creating,
    createError,
    rename,
    remove,
  } = useWorkflowList();
  const [name, setName] = useState("");
  const [showForm, setShowForm] = useState(false);
  const [action, setAction] = useState<WorkflowAction>();
  const [deleted, setDeleted] = useState(false);
  const nameField = useRef<HTMLInputElement>(null);
  const createButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!deleted || action) return;
    createButton.current?.focus();
    setDeleted(false);
  }, [action, deleted]);

  /** 打开当前工作流的画布配置。 */
  function canvasPath(id: string) {
    return "/workflows/" + encodeURIComponent(id);
  }

  /** 使用填写的名称创建空白草稿，不触发运行。 */
  function submit(event: FormEvent) {
    event.preventDefault();
    if (name.trim()) void create(name.trim());
  }

  return (
    <>
      <PageHeading
        title="工作流"
        description="连接算子、编辑草稿，并将可执行图保存为独立版本。"
        action={
          <div className="workflow-heading-actions">
            <span>调用凭证由平台管理员签发。</span>
            <button
              ref={createButton}
              type="button"
              className="primary icon-button"
              aria-haspopup="dialog"
              disabled={creating}
              onClick={() => setShowForm(true)}
            >
              <Plus size={16} aria-hidden />
              新建工作流
            </button>
          </div>
        }
      />
      {showForm && (
        <Modal
          title="新建工作流"
          description="填写名称后进入画布。"
          busy={creating}
          onClose={() => setShowForm(false)}
        >
          <form className="modal-form" onSubmit={submit}>
            <label>
              工作流名称
              <input
                ref={nameField}
                required
                data-initial-focus
                placeholder="例如：视频预检"
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            </label>
            {createError && <Feedback kind="error">{createError}</Feedback>}
            <div className="modal-actions">
              <button
                type="button"
                disabled={creating}
                onClick={() => setShowForm(false)}
              >
                取消
              </button>
              <button
                className="primary icon-button"
                disabled={creating || !name.trim()}
              >
                {creating ? "正在创建…" : "创建草稿"}
              </button>
            </div>
          </form>
        </Modal>
      )}
      {action?.type === "configure" && (
        <WorkflowSettingsDialog
          name={action.name}
          canvasPath={canvasPath(action.id)}
          onClose={() => setAction(undefined)}
          onRename={(nextName) => rename(action.id, nextName)}
        />
      )}
      {action?.type === "history" && (
        <RunHistory workflow={action.id} onClose={() => setAction(undefined)} />
      )}
      {action?.type === "delete" && (
        <ConfirmDialog
          title="删除工作流"
          description={
            "删除「" +
            action.name +
            "」后将无法打开或继续编辑，历史版本和运行记录会保留。此操作无法在界面撤销。"
          }
          label="确认删除"
          onClose={() => setAction(undefined)}
          onConfirm={async () => {
            await remove(action.id);
            setDeleted(true);
          }}
        />
      )}
      <CollectionPanel title="工作流列表" icon={Workflow}>
        {loading && <Feedback kind="loading">正在读取工作流…</Feedback>}
        {error && (
          <Feedback
            kind="error"
            action={
              <button type="button" onClick={retry}>
                重试
              </button>
            }
          >
            {error}
          </Feedback>
        )}
        {!loading && !error && !items.length && (
          <EmptyState
            icon={Workflow}
            title="还没有工作流"
            description="从一个空白草稿开始，按你的流程连接算子。"
            action={
              <button
                type="button"
                onClick={() => {
                  if (!showForm) setShowForm(true);
                  else nameField.current?.focus();
                }}
              >
                填写名称
              </button>
            }
          />
        )}
        {items.length > 0 && (
          <div className="table-scroll">
            <table className="collection-table" aria-label="工作流列表">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>草稿修订</th>
                  <th>已保存版本</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.workflow_id}>
                    <td>
                      <Link href={canvasPath(item.workflow_id)}>
                        {item.name}
                      </Link>
                    </td>
                    <td>{item.revision}</td>
                    <td>
                      <span
                        className={
                          item.latest_version ? "pill" : "pill pill-disabled"
                        }
                      >
                        {item.latest_version
                          ? "v" + item.latest_version
                          : "未保存"}
                      </span>
                    </td>
                    <td>
                      <button
                        type="button"
                        aria-haspopup="dialog"
                        onClick={() =>
                          setAction({
                            type: "configure",
                            id: item.workflow_id,
                            name: item.name,
                          })
                        }
                      >
                        配置
                      </button>
                      <button
                        type="button"
                        aria-haspopup="dialog"
                        onClick={() =>
                          setAction({
                            type: "history",
                            id: item.workflow_id,
                            name: item.name,
                          })
                        }
                      >
                        运行记录
                      </button>
                      <button
                        type="button"
                        className="danger"
                        aria-haspopup="dialog"
                        onClick={() =>
                          setAction({
                            type: "delete",
                            id: item.workflow_id,
                            name: item.name,
                          })
                        }
                      >
                        删除
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
    </>
  );
}
