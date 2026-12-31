"use client";

/** 账号密码弹窗共用焦点管理、密码确认和错误提示，不保存输入的凭证。 */
import type { ReactNode } from "react";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import {
  useChangePassword,
  usePasswordForm,
  type SavePassword,
} from "./use-password-form";
import { useAccount } from "./session-boundary";

/** 本人改密入口由侧栏和管理员本人的账号行共用。 */
export function SelfPasswordDialog({
  onClose,
}: {
  /** 取消操作并销毁表单。 */
  onClose: () => void;
}) {
  const account = useAccount();
  const save = useChangePassword();
  return (
    <PasswordDialog
      title="修改密码"
      description={account.email + " · 修改后请使用新密码重新登录。"}
      onSave={save}
      onClose={onClose}
    >
      <label>
        当前密码
        <input
          type="password"
          name="current_password"
          autoComplete="current-password"
          required
          data-initial-focus
        />
      </label>
    </PasswordDialog>
  );
}

/** 创建时插入账号字段，本人改密时插入当前密码，管理员重设只需新密码。 */
export function PasswordDialog({
  title,
  description,
  creating = false,
  children,
  onSave,
  onClose,
}: {
  title: string;
  description: string;
  creating?: boolean;
  children?: ReactNode;
  /** 提交已确认的密码和当前场景的表单字段。 */
  onSave: SavePassword;
  /** 放弃本次输入。 */
  onClose: () => void;
}) {
  const { busy, error, submit } = usePasswordForm(onSave);
  return (
    <Modal
      title={title}
      description={description}
      busy={busy}
      onClose={onClose}
    >
      <form className="modal-form" method="post" onSubmit={submit}>
        {children}
        <label>
          {creating ? "初始密码" : "新密码"}
          <input
            type="password"
            name="password"
            autoComplete="new-password"
            placeholder={creating ? "请输入初始密码" : "请输入新密码"}
            required
            data-initial-focus={!children || undefined}
          />
        </label>
        <label>
          确认密码
          <input
            type="password"
            name="confirmation"
            autoComplete="new-password"
            placeholder="再次输入密码"
            required
          />
        </label>
        {error && <Feedback kind="error">{error}</Feedback>}
        <div className="modal-actions">
          <button type="button" disabled={busy} onClick={onClose}>
            取消
          </button>
          <button type="submit" className="primary" disabled={busy}>
            {creating ? "确认添加" : "保存密码"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
