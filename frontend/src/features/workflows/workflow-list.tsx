"use client";

/** 工作台目录展示已保存的工作流并提供创建入口。 */
import { GitBranch } from "lucide-react";
import Link from "next/link";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { Modal } from "../../components/modal";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { runStatusText } from "./run-status";
import { useWorkflowList } from "./use-workflow-list";

/** 工作流目录展示最近运行状态及维护操作。 */
export function WorkflowList() {
  const screen = useWorkflowList();
  const { items, query, setQuery } = screen;
  return (
    <>
      <PageHeading
        title="工作流"
        description="把数据集、可复用的工作节点与输出数据集连成流程。"
        action={
          <button type="button" className="primary" onClick={screen.openCreate}>
            创建工作流
          </button>
        }
      />
      <CollectionPanel
        title="全部工作流"
        icon={GitBranch}
        filters={
          <SearchField
            label="搜索工作流"
            placeholder="搜索名称"
            value={query}
            onChange={setQuery}
          />
        }
      >
        <ResourceFeedback {...screen.resource} />
        {items?.length === 0 && (
          <EmptyState
            icon={GitBranch}
            title={query ? "没有匹配的工作流" : "还没有工作流"}
            action={
              query ? (
                <button type="button" onClick={() => setQuery("")}>
                  清空搜索
                </button>
              ) : (
                <button type="button" onClick={screen.openCreate}>
                  创建第一个工作流
                </button>
              )
            }
          />
        )}
        {!!items?.length && (
          <div className="table-scroll">
            <table className="collection-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>最近运行状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.workflow_id}>
                    <td>
                      <Link
                        href={"/workflows/" + item.workflow_id}
                        target="_blank"
                        rel="noopener"
                        title="在新标签页打开"
                      >
                        {item.name}
                      </Link>
                    </td>
                    <td>
                      <span className="pill">
                        {item.last_run_status
                          ? runStatusText[item.last_run_status]
                          : "未运行"}
                      </span>
                    </td>
                    <td>
                      <div className="workflow-actions">
                        <Link
                          href={"/workflows/" + item.workflow_id}
                          target="_blank"
                          rel="noopener"
                          title="在新标签页打开"
                        >
                          {item.editable ? "编辑" : "查看"}
                        </Link>
                        <Link
                          href={"/workflows/" + item.workflow_id + "?tab=runs"}
                        >
                          运行结果
                        </Link>
                        {item.editable &&
                          (item.deletable ? (
                            <button
                              className="danger"
                              type="button"
                              onClick={() => screen.openDelete(item)}
                            >
                              删除
                            </button>
                          ) : (
                            <span className="muted">已保留运行快照</span>
                          ))}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
      {screen.deleting && (
        <ConfirmDialog
          title="删除工作流"
          description={
            "确定删除「" + screen.deleting.name + "」？删除后无法恢复。"
          }
          label="确认删除"
          onClose={screen.closeDelete}
          onConfirm={screen.confirmDelete}
        />
      )}
      {screen.creating && (
        <Modal
          title="创建工作流"
          busy={screen.busy}
          onClose={screen.closeCreate}
        >
          <form
            className="modal-form"
            onSubmit={(event) => {
              event.preventDefault();
              screen.submit();
            }}
          >
            <label>
              工作流名称
              <input
                value={screen.name}
                required
                maxLength={80}
                data-initial-focus
                readOnly={screen.busy}
                onChange={(event) => screen.setName(event.target.value)}
              />
            </label>
            {screen.error && <Feedback kind="error">{screen.error}</Feedback>}
            <div className="modal-actions">
              <button
                type="button"
                disabled={screen.busy}
                onClick={screen.closeCreate}
              >
                取消
              </button>
              <button
                type="submit"
                className="primary"
                disabled={screen.busy || !screen.name.trim()}
              >
                {screen.busy ? "正在保存…" : "保存"}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </>
  );
}
