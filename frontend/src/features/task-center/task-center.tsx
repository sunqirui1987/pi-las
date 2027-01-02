"use client";

/** 快捷任务面板与宽视图共享搜索、回执及列表清理操作。 */
import {
  ArrowLeft,
  Boxes,
  Workflow,
  ListChecks,
  Expand,
  Shrink,
  Trash2,
} from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import type { TaskGroup, TaskSummary } from "../../adapters/task-center/tasks";
import { SearchField } from "../../components/collection-panel";
import { EmptyState, Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { TaskDetails } from "./task-details";
import { taskKindText, TaskStatus, TaskTime } from "./task-fields";
import { useTaskList } from "./use-task-center";

/** 登录后固定显示任务入口，关闭面板时清除浏览状态。 */
export function TaskCenter() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        className="primary task-center-launcher"
        aria-label="任务中心"
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
      >
        <ListChecks size={19} aria-hidden />
        <span>任务中心</span>
      </button>
      {open && <TaskCenterPanel onClose={() => setOpen(false)} />}
    </>
  );
}

/** 分类名只描述列表范围，行内仍展示精确状态。 */
const groups: Record<TaskGroup, string> = {
  all: "全部",
  active: "运行中",
  completed: "已完成",
  failed: "失败",
};

/** 在快捷面板和完整视图中复用列表，查看详情时保留查询、滚动位置及焦点。 */
function TaskCenterPanel({
  onClose,
}: {
  /** 关闭整个任务中心。 */
  onClose: () => void;
}) {
  const [expanded, setExpanded] = useState(false);
  const [task, setTask] = useState<TaskSummary>();
  const list = useTaskList(!task);
  const { page, group, query, filter, prompt, undo, busy, error } = list;
  const scroller = useRef<HTMLDivElement>(null);
  const previous = useRef<HTMLButtonElement | null>(null);
  const back = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (task) {
      back.current?.focus();
    } else {
      previous.current?.focus({ preventScroll: true });
    }
  }, [task]);
  const data = page.value;
  const counts = data?.counts;
  const totals = counts && {
    ...counts,
    all: counts.completed + counts.failed + counts.active,
  };
  const next = data?.next_cursor;
  const number = list.cursors.length;
  const count =
    group === "all"
      ? (counts?.completed ?? 0) + (counts?.failed ?? 0)
      : (counts?.[group] ?? 0);
  const finished = group === "all" ? "已结束" : groups[group];
  const single = prompt && "id" in prompt.input;

  /** 翻页后滚动到新页顶部，不重建外层弹窗。 */
  function paginate(cursors: string[]) {
    list.setCursors(cursors);
    if (scroller.current) {
      scroller.current.scrollTop = 0;
    }
  }
  return (
    <Modal
      title="任务中心"
      className={
        "task-center-panel" + (expanded ? " task-center-expanded" : "")
      }
      busy={busy}
      onClose={onClose}
      headerAction={
        <button
          type="button"
          className="icon-button"
          aria-label={expanded ? "收起任务中心" : "展开任务中心"}
          onClick={() => setExpanded(!expanded)}
        >
          {expanded ? <Shrink size={17} /> : <Expand size={17} />}
        </button>
      }
    >
      {task && (
        <>
          <button
            className="task-center-back"
            ref={back}
            type="button"
            onClick={() => setTask(undefined)}
          >
            <ArrowLeft size={16} />
            返回任务列表
          </button>
          <TaskDetails task={task} />
        </>
      )}
      <section className="task-index" hidden={!!task} aria-label="我发起的任务">
        <div className="task-tools">
          <SearchField
            label="搜索任务名称"
            placeholder="搜索任务名称"
            value={query}
            onChange={(value) => filter(group, value)}
          />
          {group !== "active" && count > 0 && !page.error && (
            <button
              type="button"
              className="task-clear"
              disabled={busy}
              onClick={() =>
                list.confirm({ group, query: query.trim(), count }, finished)
              }
            >
              <Trash2 size={14} />
              清空{finished}
            </button>
          )}
        </div>
        <div className="task-tabs" role="group" aria-label="任务分类">
          {(Object.keys(groups) as TaskGroup[]).map((key) => (
            <button
              type="button"
              key={key}
              aria-pressed={key === group}
              onClick={() => filter(key, query)}
            >
              {groups[key]}
              <span>{totals?.[key] ?? "–"}</span>
            </button>
          ))}
        </div>
        <ResourceFeedback {...page} />
        <div className="task-results" ref={scroller}>
          {!page.error && data?.items.length === 0 && (
            <EmptyState
              icon={ListChecks}
              title={group !== "all" || query ? "没有匹配的任务" : "暂无任务"}
              description={
                group === "all" && !query
                  ? "运行算子或工作流后，进度会显示在这里。"
                  : undefined
              }
            />
          )}
          {!page.error &&
            data?.items.length === 0 &&
            (group !== "all" || query) && (
              <button type="button" onClick={() => filter("all", "")}>
                清空条件
              </button>
            )}
          {!page.error && !!data?.items.length && (
            <ul className="task-center-list" aria-label="任务列表">
              {data.items.map((item) => {
                const Icon = item.kind === "workflow" ? Workflow : Boxes;
                const name = item.name || item.resource_id;
                const active =
                  item.status === "PENDING" || item.status === "RUNNING";
                return (
                  <li key={item.id}>
                    <button
                      className="task-open"
                      type="button"
                      onClick={(event) => {
                        previous.current = event.currentTarget;
                        setTask(item);
                      }}
                    >
                      <span className="task-mark" data-kind={item.kind}>
                        <Icon size={18} aria-hidden />
                      </span>
                      <span className="task-center-row-name">
                        <strong title={name}>{name}</strong>
                        <small>
                          {taskKindText[item.kind]}{" "}
                          {!!item.steps && (
                            <>
                              · 步骤 {item.completed_steps ?? 0}/
                              {item.steps}{" "}
                            </>
                          )}
                          · <TaskTime value={item.submitted_at} />
                        </small>
                      </span>
                      <TaskStatus status={item.status} />
                    </button>
                    {!active && (
                      <button
                        type="button"
                        className="task-delete icon-button"
                        disabled={busy}
                        aria-label={"删除记录 " + name}
                        title="从我的任务列表删除"
                        onClick={() =>
                          list.confirm({ id: item.id, count: 1 }, name)
                        }
                      >
                        <Trash2 size={15} />
                      </button>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </div>
        {undo && !prompt && (
          <div className="task-undo" role="status">
            <span>{error || "已移除 " + undo.input.count + " 条记录"}</span>
            <button
              type="button"
              disabled={busy}
              onClick={() => void list.submit()}
            >
              {error ? "重试撤销" : "撤销"}
            </button>
          </div>
        )}
        {(number > 1 || next) && (
          <nav className="task-center-pages" aria-label="任务列表分页">
            <button
              type="button"
              disabled={number === 1}
              onClick={() => paginate(list.cursors.slice(0, -1))}
            >
              上一页
            </button>
            <small>第 {number} 页</small>
            <button
              type="button"
              disabled={!next}
              onClick={() => next && paginate([...list.cursors, next])}
            >
              下一页
            </button>
          </nav>
        )}
      </section>
      {prompt && (
        <Modal
          title={
            single
              ? "删除这条任务记录？"
              : "清空 " + prompt.input.count + " 条任务记录？"
          }
          busy={busy}
          onClose={list.cancel}
          footer={
            <>
              <button
                type="button"
                data-initial-focus
                disabled={busy}
                onClick={list.cancel}
              >
                取消
              </button>
              <button
                type="button"
                className="danger"
                disabled={busy}
                onClick={() => void list.submit()}
              >
                {single ? "确认删除" : "确认清空"}
              </button>
            </>
          }
        >
          <p>
            {single
              ? "将从列表移除「" + prompt.label + "」。"
              : "将清空所有页中" +
                (query.trim() ? "匹配「" + query.trim() + "」的" : "") +
                prompt.label +
                "记录。"}
            工作流的运行记录和最近状态也会同步更新。仅影响你本人，原始回执和结果数据集保留。
          </p>
          {error && <Feedback kind="error">{error}</Feedback>}
        </Modal>
      )}
    </Modal>
  );
}
