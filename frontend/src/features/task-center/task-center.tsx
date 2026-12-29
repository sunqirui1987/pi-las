"use client";

import { ArrowLeft, ChevronRight, ListChecks } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import type { TaskSummary } from "../../adapters/task-center/tasks";
import { EmptyState } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { TaskDetails } from "./task-details";
import { taskKindText, TaskStatus, TaskTime } from "./task-fields";
import { useTaskPage } from "./use-task-center";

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

/** 在同一面板切换列表和详情，返回时保留分页。 */
function TaskCenterPanel({ onClose }: { onClose: () => void }) {
  const [cursors, setCursors] = useState([""]);
  const [task, setTask] = useState<TaskSummary>();
  const [restoreFocus, setRestoreFocus] = useState(false);
  const back = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (task) back.current?.focus();
  }, [task]);

  return (
    <Modal title="任务中心" className="task-center-panel" onClose={onClose}>
      {task ? (
        <>
          <button
            className="task-center-back"
            ref={back}
            type="button"
            onClick={() => {
              setRestoreFocus(true);
              setTask(undefined);
            }}
          >
            <ArrowLeft size={16} aria-hidden /> 返回任务列表
          </button>
          <TaskDetails task={task} />
        </>
      ) : (
        <TaskList
          cursor={cursors[cursors.length - 1]}
          number={cursors.length}
          restoreFocus={restoreFocus}
          onSelect={setTask}
          onPrevious={() => setCursors((pages) => pages.slice(0, -1))}
          onNext={(cursor) => setCursors((pages) => [...pages, cursor])}
        />
      )}
    </Modal>
  );
}

/** 展示任务状态及分页操作；激活行后在当前面板打开回执。 */
function TaskList({
  cursor,
  number,
  restoreFocus,
  onSelect,
  onPrevious,
  onNext,
}: {
  cursor: string;
  number: number;
  restoreFocus: boolean;
  /** 选择要查看的任务。 */
  onSelect: (item: TaskSummary) => void;
  /** 返回较新的分页。 */
  onPrevious: () => void;
  /** 打开游标后的记录。 */
  onNext: (cursor: string) => void;
}) {
  const page = useTaskPage(cursor);
  const heading = useRef<HTMLParagraphElement>(null);
  useLayoutEffect(() => {
    if (restoreFocus || cursor) heading.current?.focus();
  }, [cursor, restoreFocus]);
  const items = page.error ? undefined : page.value?.items;
  const next = page.error ? undefined : page.value?.next_cursor;
  return (
    <>
      <p className="muted" ref={heading} tabIndex={-1}>
        我发起的任务 · 按发起时间排序
      </p>
      <ResourceFeedback {...page} />
      {items?.length === 0 && (
        <EmptyState
          icon={ListChecks}
          title={cursor ? "此页没有任务" : "还没有任务"}
          description={
            cursor ? undefined : "运行算子或工作流后，进度会显示在这里。"
          }
        />
      )}
      {!!items?.length && (
        <ul className="task-center-list" aria-label="任务列表">
          {items.map((item) => (
            <li key={item.id}>
              <button type="button" onClick={() => onSelect(item)}>
                <span className="task-center-row-name">
                  <strong>{item.name || item.resource_id}</strong>
                  <small>
                    {taskKindText[item.kind]} ·{" "}
                    <TaskTime value={item.submitted_at} />
                  </small>
                </span>
                <TaskStatus status={item.status} />
                <ChevronRight size={16} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      {(number > 1 || next) && (
        <nav className="task-center-pages" aria-label="任务列表分页">
          <button
            type="button"
            disabled={number === 1}
            onClick={() => {
              heading.current?.focus();
              onPrevious();
            }}
          >
            上一页
          </button>
          <small>第 {number} 页</small>
          <button
            type="button"
            disabled={!next}
            onClick={() => next && onNext(next)}
          >
            下一页
          </button>
        </nav>
      )}
    </>
  );
}
