"use client";

/** 工作台目录展示已保存的工作流并提供创建入口。 */
import { GitBranch, Plus } from "lucide-react";
import { CatalogPanel, SearchField } from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { RunHistory } from "./run-panel";
import { WorkflowCard } from "./workflow-card";
import { useWorkflowList } from "./use-workflow-list";

/** 工作流目录展示最近运行状态及维护操作。 */
export function WorkflowList() {
  const screen = useWorkflowList();
  const { items, query, setQuery } = screen;
  return (
    <>
      <CatalogPanel
        title="工作流"
        search={
          <SearchField
            label="搜索工作流"
            placeholder="搜索工作流"
            value={query}
            onChange={setQuery}
          />
        }
      >
        <ResourceFeedback {...screen.resource} />
        {items?.length === 0 && query.trim() ? (
          <EmptyState
            icon={GitBranch}
            title="没有匹配的工作流"
            action={
              <button type="button" onClick={() => setQuery("")}>
                清空搜索
              </button>
            }
          />
        ) : (
          <ul className="catalog-grid workflow-grid" aria-label="全部工作流">
            {!query.trim() && (
              <li>
                <button
                  type="button"
                  className="workflow-create"
                  onClick={screen.openCreate}
                >
                  <Plus size={23} strokeWidth={1.7} aria-hidden />
                  新建工作流
                </button>
              </li>
            )}
            {items?.map((item) => (
              <li key={item.workflow_id}>
                <WorkflowCard
                  item={item}
                  onHistory={screen.openHistory}
                  onDelete={screen.openDelete}
                />
              </li>
            ))}
          </ul>
        )}
      </CatalogPanel>
      {screen.historyID && (
        <RunHistory
          name={screen.historyName}
          workflowID={screen.historyID}
          run={screen.runID}
          onClose={() => screen.openHistory("")}
          onSelect={(id) => screen.openHistory(screen.historyID, id)}
        />
      )}
      {screen.deleting && (
        <ConfirmDialog
          title="删除工作流"
          description={
            "确定删除「" +
            screen.deleting.name +
            "」？工作流无法恢复。已提交的运行仍可在任务中心查看。"
          }
          label="确认删除"
          onClose={screen.closeDelete}
          onConfirm={screen.confirmDelete}
        />
      )}
      {screen.creating && (
        <Modal
          title="新建工作流"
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
                placeholder="输入工作流名称"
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
                {screen.busy ? "正在创建…" : "创建"}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </>
  );
}
