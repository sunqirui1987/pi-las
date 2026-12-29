"use client";

import { Users } from "lucide-react";
import type { Account } from "../../adapters/accounts/accounts";
import { useState, type FormEvent } from "react";
import {
  issueInvitation,
  listUsers,
  setUserDisabled,
} from "../../adapters/admin/admin";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { Modal } from "../../components/modal";
import { EmptyState, Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { field, useTask } from "../shared/use-task";

/** 管理全平台账号，默认展示账号列表。 */
export function UserDirectory() {
  const users = useResource(listUsers);
  const task = useTask();
  const [query, setQuery] = useState("");
  const [role, setRole] = useState("");
  const [status, setStatus] = useState("");
  const [creating, setCreating] = useState(false);
  const [invitation, setInvitation] = useState<{
    url: string;
    expiresAt: string;
  }>();
  const [stateTarget, setStateTarget] = useState<Account>();
  const term = query.trim().toLowerCase();
  const visible = users.value?.filter(
    (item) =>
      (item.name.toLowerCase().includes(term) ||
        item.email.toLowerCase().includes(term)) &&
      (!role || item.role === role) &&
      (!status || item.disabled === (status === "disabled")),
  );

  /** 生成可复制的邀请链接；片段不会随导航请求发送给服务端。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    void task.run(async () => {
      const result = await issueInvitation(field(data, "email"));
      const link = new URL("/invite", window.location.origin);
      link.hash = result.token;
      setInvitation({ url: link.href, expiresAt: result.expires_at });
    });
  }

  return (
    <div className="admin-workspace">
      <PageHeading
        title="用户管理"
        description="邀请成员，查看及停用登录账号。"
        action={
          <button
            className="primary"
            aria-haspopup="dialog"
            onClick={() => {
              task.clearError();
              setInvitation(undefined);
              setCreating(true);
            }}
          >
            邀请成员
          </button>
        }
      />
      {creating && (
        <Modal
          title="邀请成员"
          description="成员通过一次性链接自行设置密码。"
          busy={task.busy}
          onClose={() => {
            setInvitation(undefined);
            setCreating(false);
            users.retry();
          }}
        >
          {invitation ? (
            <div className="modal-form">
              <label>
                邀请链接
                <input
                  value={invitation.url}
                  readOnly
                  onFocus={(event) => event.target.select()}
                />
              </label>
              <p className="muted">
                仅本次显示，{new Date(invitation.expiresAt).toLocaleString()}{" "}
                过期。
              </p>
            </div>
          ) : (
            <form className="modal-form" onSubmit={submit}>
              <label>
                邮箱
                <input
                  name="email"
                  required
                  type="email"
                  maxLength={254}
                  data-initial-focus
                />
              </label>
              {task.error && <Feedback kind="error">{task.error}</Feedback>}
              <div className="modal-actions">
                <button
                  type="button"
                  disabled={task.busy}
                  onClick={() => setCreating(false)}
                >
                  取消
                </button>
                <button className="primary" disabled={task.busy}>
                  生成邀请链接
                </button>
              </div>
            </form>
          )}
        </Modal>
      )}
      <CollectionPanel
        title="账号列表"
        icon={Users}
        filters={
          <>
            <SearchField
              label="搜索用户"
              placeholder="按姓名或邮箱搜索"
              value={query}
              onChange={setQuery}
            />
            <select
              aria-label="平台角色"
              value={role}
              onChange={(event) => setRole(event.target.value)}
            >
              <option value="">所有角色</option>
              <option value="platform_admin">平台管理员</option>
              <option value="user">成员</option>
            </select>
            <select
              aria-label="账号状态"
              value={status}
              onChange={(event) => setStatus(event.target.value)}
            >
              <option value="">所有状态</option>
              <option value="active">已启用</option>
              <option value="disabled">已停用</option>
            </select>
          </>
        }
      >
        <ResourceFeedback {...users} />
        {visible?.length === 0 && (
          <EmptyState
            icon={Users}
            title="没有匹配的用户"
            action={
              <button
                onClick={() => {
                  setQuery("");
                  setRole("");
                  setStatus("");
                }}
              >
                清空条件
              </button>
            }
          />
        )}
        {Boolean(visible?.length) && (
          <div className="table-scroll">
            <table className="collection-table">
              <thead>
                <tr>
                  <th>姓名</th>
                  <th>邮箱</th>
                  <th>平台角色</th>
                  <th>状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {visible?.map((item) => (
                  <tr key={item.id}>
                    <td>{item.name}</td>
                    <td>{item.email}</td>
                    <td>
                      {item.role === "platform_admin" ? "平台管理员" : "成员"}
                    </td>
                    <td>
                      <span
                        className={
                          item.disabled
                            ? "pill pill-disabled"
                            : "pill pill-active"
                        }
                      >
                        {item.disabled ? "已停用" : "已启用"}
                      </span>
                    </td>
                    <td>
                      {item.role !== "platform_admin" && (
                        <button
                          disabled={task.busy}
                          aria-haspopup="dialog"
                          onClick={() => setStateTarget(item)}
                        >
                          {item.disabled ? "启用账号" : "停用账号"}
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CollectionPanel>
      {stateTarget && (
        <ConfirmDialog
          title={stateTarget.disabled ? "启用账号" : "停用账号"}
          description={
            stateTarget.disabled
              ? stateTarget.name + " 将可以重新登录。"
              : stateTarget.name + " 的当前登录会话将立即失效。"
          }
          label={stateTarget.disabled ? "确认启用" : "确认停用"}
          onClose={() => setStateTarget(undefined)}
          onConfirm={async () => {
            await setUserDisabled(stateTarget.id, !stateTarget.disabled);
            users.retry();
          }}
        />
      )}
    </div>
  );
}
