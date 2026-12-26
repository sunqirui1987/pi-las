"use client";

import { useState } from "react";
import { Feedback } from "./feedback";
import { Modal } from "./modal";

/** 影响已有资源的操作须确认；失败后留在弹窗中供用户重试。 */
export function ConfirmDialog({
  title,
  description,
  label,
  onClose,
  onConfirm,
}: {
  title: string;
  description: string;
  label: string;
  onClose: () => void;
  onConfirm: () => void | Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  /** 完成写入后再关闭，不在请求进行中释放操作入口。 */
  async function confirm() {
    setBusy(true);
    setError("");
    try {
      await onConfirm();
      onClose();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "操作失败，请重试。",
      );
      setBusy(false);
    }
  }

  return (
    <Modal
      title={title}
      description={description}
      busy={busy}
      onClose={onClose}
    >
      {error && <Feedback kind="error">{error}</Feedback>}
      <div className="modal-actions">
        <button
          type="button"
          data-initial-focus
          disabled={busy}
          onClick={onClose}
        >
          取消
        </button>
        <button
          type="button"
          className="danger"
          disabled={busy}
          onClick={() => void confirm()}
        >
          {busy ? "正在处理…" : label}
        </button>
      </div>
    </Modal>
  );
}
