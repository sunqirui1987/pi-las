"use client";

import { useState, type FormEvent } from "react";
import Link from "next/link";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { useTask } from "../shared/use-task";

/** 配置工作流名称，画布中的节点配置由编辑器独立维护。 */
export function WorkflowSettingsDialog({
  name,
  canvasPath,
  onClose,
  onRename,
}: {
  name: string;
  canvasPath: string;
  onClose: () => void;
  onRename: (name: string) => Promise<void>;
}) {
  const [value, setValue] = useState(name);
  const task = useTask();

  /** 成功后关闭；失败时保留输入，用户可以重试。 */
  function submit(event: FormEvent) {
    event.preventDefault();
    if (task.busy || !value.trim() || value.trim() === name) return;
    void task.run(async () => {
      await onRename(value.trim());
      onClose();
    });
  }

  return (
    <Modal
      title="配置工作流"
      description="修改名称，或进入画布调整节点、连线和参数。"
      busy={task.busy}
      onClose={onClose}
    >
      <form className="modal-form" onSubmit={submit}>
        <label>
          工作流名称
          <input
            required
            data-initial-focus
            maxLength={160}
            value={value}
            disabled={task.busy}
            onChange={(event) => setValue(event.target.value)}
          />
        </label>
        {task.error && <Feedback kind="error">{task.error}</Feedback>}
        {!task.busy && <Link href={canvasPath}>进入画布</Link>}
        <div className="modal-actions">
          <button type="button" disabled={task.busy} onClick={onClose}>
            取消
          </button>
          <button
            className="primary"
            disabled={task.busy || !value.trim() || value.trim() === name}
          >
            {task.busy ? "正在保存…" : "保存配置"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
