"use client";

/** 平台管理员直接添加用户，并从账号列表维护密码与成员状态。 */
import { Users } from "lucide-react";
import { useState } from "react";
import {
  PasswordDialog,
  SelfPasswordDialog,
} from "../accounts/password-dialog";
import { useAccount } from "../accounts/session-boundary";
import { useUserDirectory } from "./use-user-directory";
import {
  CollectionPanel,
  SearchField,
} from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";

/** 管理全平台账号，默认展示账号列表。 */
export function UserDirectory() {
  const account = useAccount();
  const { users, action, notice, open, close, add, reset, toggle } =
    useUserDirectory();
  const passwordTarget = action?.kind === "password" ? action.user : undefined;
  const stateTarget = action?.kind === "status" ? action.user : undefined;
  const [query, setQuery] = useState("");
  const [role, setRole] = useState("");
  const [status, setStatus] = useState("");
  const term = query.trim().toLowerCase();
  const visible = users.value?.filter(
    (item) =>
      (item.name.toLowerCase().includes(term) ||
        item.email.toLowerCase().includes(term)) &&
      (!role || item.role === role) &&
      (!status || item.disabled === (status === "disabled")),
  );

  return (
    <div className="admin-workspace">
      <PageHeading
        title="用户管理"
        description="添加成员或平台管理员，管理账号密码和登录状态。"
        action={
          <button
            className="primary"
            aria-haspopup="dialog"
            onClick={() => open({ kind: "create" })}
          >
            添加用户
          </button>
        }
      />
      {notice && (
        <div role="status" className="user-notice">
          {notice}
        </div>
      )}
      {action?.kind === "create" && (
        <PasswordDialog
          title="添加用户"
          description="创建后，用户可使用邮箱和初始密码登录。"
          creating
          onSave={add}
          onClose={close}
        >
          <label>
            姓名
            <input
              name="name"
              required
              maxLength={80}
              autoComplete="off"
              data-initial-focus
            />
          </label>
          <label>
            邮箱
            <input
              name="email"
              type="email"
              required
              maxLength={254}
              autoComplete="off"
            />
          </label>
          <label>
            平台角色
            <select name="role" required defaultValue="user">
              <option value="user">成员</option>
              <option value="platform_admin">平台管理员</option>
            </select>
          </label>
        </PasswordDialog>
      )}
      {passwordTarget?.id === account.id && (
        <SelfPasswordDialog onClose={close} />
      )}
      {passwordTarget?.role === "user" && (
        <PasswordDialog
          title="修改成员密码"
          description={
            passwordTarget.email + " · 保存后该成员的当前登录会话将立即失效。"
          }
          onSave={(_, password) => reset(passwordTarget, password)}
          onClose={close}
        />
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
                      <div className="user-actions">
                        {(item.id === account.id || item.role === "user") && (
                          <button
                            aria-haspopup="dialog"
                            aria-label={"修改密码 · " + item.email}
                            onClick={() =>
                              open({ kind: "password", user: item })
                            }
                          >
                            修改密码
                          </button>
                        )}
                        {item.role === "user" && (
                          <button
                            aria-haspopup="dialog"
                            onClick={() => open({ kind: "status", user: item })}
                          >
                            {item.disabled ? "启用账号" : "停用账号"}
                          </button>
                        )}
                        {item.role === "platform_admin" &&
                          item.id !== account.id && (
                            <span className="muted">仅本人可改密</span>
                          )}
                      </div>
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
          onClose={close}
          onConfirm={() => toggle(stateTarget)}
        />
      )}
    </div>
  );
}
