"use client";

/** 工作台目录展示已保存的工作流并提供创建入口。 */
import { useRef } from "react";
import { Download, Upload, GitBranch, Plus } from "lucide-react";
import { CatalogPanel, SearchField } from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { RunHistory } from "./run-panel";
import { WorkflowTransferDialogs } from "./workflow-transfer";
import { WorkflowCard } from "./workflow-card";
import { useWorkflowList } from "./use-workflow-list";

/** 工作流目录展示最近运行状态及维护操作。 */
export function WorkflowList() {
  const screen = useWorkflowList();
  const { items, query, setQuery, transfer } = screen;
  const picker = useRef<HTMLInputElement>(null);
  const { selected } = transfer;
  /** 打开原生文件选择器，取消时保留现有预览。 */
  function selectFiles() {
    picker.current?.click();
  }
  return (
    <>
      <input
        ref={picker}
        type="file"
        accept=".json,application/json"
        multiple
        hidden
        aria-label="选择工作流文件"
        onChange={(event) => {
          const files = Array.from(event.target.files ?? []);
          event.target.value = "";
          transfer.preview(files);
        }}
      />
      <CatalogPanel
        title="工作流"
        search={
          <div className="workflow-tools">
            <SearchField
              label="搜索工作流"
              placeholder="搜索工作流"
              value={query}
              onChange={setQuery}
            />
            {selected ? (
              <>
                <button
                  type="button"
                  onClick={() => transfer.setSelected(undefined)}
                >
                  取消
                </button>
                <button
                  type="button"
                  className="primary"
                  disabled={!selected.length}
                  onClick={() => transfer.prepareExport(selected)}
                >
                  <Download size={16} aria-hidden />
                  导出 {selected.length} 条
                </button>
              </>
            ) : (
              <>
                <button type="button" onClick={selectFiles}>
                  <Upload size={16} aria-hidden />
                  导入
                </button>
                <button
                  type="button"
                  disabled={!screen.resource.value?.items.length}
                  onClick={() => transfer.setSelected([])}
                >
                  <Download size={16} aria-hidden />
                  导出
                </button>
              </>
            )}
          </div>
        }
      >
        {selected && (
          <span className="muted" role="status">
            选择要导出的工作流，已选 {selected.length} / 20 条
          </span>
        )}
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
            {!selected && !query.trim() && (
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
                  selected={selected?.includes(item.workflow_id)}
                  onToggle={transfer.toggle}
                  onExport={transfer.prepareExport}
                  onHistory={screen.openHistory}
                  onDelete={screen.openDelete}
                />
              </li>
            ))}
          </ul>
        )}
      </CatalogPanel>
      <WorkflowTransferDialogs transfer={transfer} selectFiles={selectFiles} />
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
