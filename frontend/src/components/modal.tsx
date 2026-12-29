"use client";

/** 统一管理模态窗口焦点和关闭行为，支持在已有弹窗上查看详情。 */
import { X } from "lucide-react";
import { useId, useLayoutEffect, useRef, type ReactNode } from "react";

/** 原生模态窗口负责键盘焦点与背景隔离；业务决定何时允许关闭。 */
export function Modal({
  title,
  description,
  wide,
  busy,
  className,
  headerAction,
  footer,
  onClose,
  children,
}: {
  title: string;
  description?: string;
  wide?: boolean;
  busy?: boolean;
  className?: string;
  headerAction?: ReactNode;
  footer?: ReactNode;
  /** 关闭当前层，由调用方保留底层内容。 */
  onClose: () => void;
  children: ReactNode;
}) {
  const element = useRef<HTMLDialogElement>(null);
  const id = useId();

  useLayoutEffect(() => {
    const dialog = element.current;
    if (!dialog) return;
    const previous = document.activeElement;
    dialog.showModal();
    dialog.querySelector<HTMLElement>("[data-initial-focus]")?.focus();
    return () => {
      dialog.close();
      if (previous instanceof HTMLElement && previous.isConnected) {
        previous.focus({ preventScroll: true });
      }
    };
  }, []);

  return (
    <dialog
      ref={element}
      className={["modal", wide && "modal-wide", className]
        .filter(Boolean)
        .join(" ")}
      aria-labelledby={id}
      aria-describedby={description ? id + "-description" : undefined}
      aria-busy={busy || undefined}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) {
          onClose();
        }
      }}
    >
      <header className="modal-header">
        <div>
          <h2 id={id}>{title}</h2>
          {description && <p id={id + "-description"}>{description}</p>}
        </div>
        {headerAction}
        <button
          className="icon-button modal-close"
          type="button"
          aria-label="关闭弹窗"
          disabled={busy}
          onClick={onClose}
        >
          <X size={18} aria-hidden />
        </button>
      </header>
      <div className="modal-body">{children}</div>
      {footer && (
        <footer className="modal-actions modal-footer">{footer}</footer>
      )}
    </dialog>
  );
}
