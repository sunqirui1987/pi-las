/** 展示共享工作台的客户令牌，仅平台管理员能生成和删除。 */
"use client";

import { CodeBlock } from "../../components/code-block";
import { recordingTime } from "../../components/recording-time";
import { Copy, Eye, EyeOff, KeyRound, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import {
  issueToken,
  displayTokens,
  type DisplayToken,
  revokeToken,
} from "../../adapters/tokens/tokens";
import { CollectionPanel } from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { EmptyState, Feedback } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useAccount } from "../accounts/session-boundary";
import { useResource } from "../shared/use-resource";
import { field, useTask } from "../shared/use-task";

/** 完整值只在当前管理页渲染，复制失败时保留手动选择。 */
function KeyValue({ token }: { token: DisplayToken }) {
  const [hidden, setHidden] = useState(true);
  const [copied, setCopied] = useState("");
  /** 操作系统剪贴板由用户明确触发，不把明文写入浏览器存储。 */
  async function copy() {
    if (!token.secret) {
      return;
    }
    try {
      await navigator.clipboard.writeText(token.secret);
      setCopied("已复制");
    } catch {
      setCopied("请手动复制");
    }
  }
  if (token.secret) {
    return (
      <div className="key-value">
        <code>
          {hidden ? "••••••••" + token.secret.slice(-4) : token.secret}
        </code>
        <button type="button" onClick={() => setHidden(!hidden)}>
          {hidden ? (
            <Eye size={14} aria-hidden />
          ) : (
            <EyeOff size={14} aria-hidden />
          )}
          {hidden ? "显示" : "隐藏"}
        </button>
        <button
          type="button"
          onClick={() => void copy()}
          aria-label={"复制 " + token.name + " 的 API Key"}
        >
          <Copy size={14} aria-hidden />
          {copied || "复制"}
        </button>
      </div>
    );
  }
  return (
    <span className="muted">无法解密，请联系平台管理员检查网关密钥备份</span>
  );
}

/** 所有成员可查看并复制完整 Key，管理操作仅对平台管理员开放。 */
export function ApiKeys() {
  const canManage = useAccount().role === "platform_admin";
  const tokens = useResource(displayTokens);
  const task = useTask();
  const [issuing, setIssuing] = useState(false);
  const [duration, setDuration] = useState("90");
  const [secret, setSecret] = useState("");
  const [revoking, setRevoking] = useState<{ id: string; name: string }>();

  /** 打开独立的创建表单，不会更改或删除正在使用的 Key。 */
  function openIssue() {
    task.clearError();
    setDuration("90");
    setIssuing(true);
  }

  /** 关闭弹窗即清除明文，重新打开时只显示签发表单。 */
  function closeIssue() {
    setSecret("");
    setIssuing(false);
  }

  /** 签发后立即展示，同时刷新管理列表。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    void task.run(async () => {
      const days = duration === "custom" ? field(data, "days") : duration;
      const result = await issueToken(field(data, "name"), Number(days));
      setSecret(result.secret);
      tokens.retry();
    });
  }

  return (
    <>
      <PageHeading
        title="API Keys"
        description="任一有效 Key 均可调用当前工作台的全部客户 API，包括设备上传、算子和训练取数。"
        action={
          canManage && (
            <button
              className="primary"
              type="button"
              aria-haspopup="dialog"
              onClick={openIssue}
            >
              <KeyRound size={16} aria-hidden />
              生成 API Key
            </button>
          )
        }
      />
      <section aria-label="API Key 列表">
        <CollectionPanel title="调用凭证" icon={KeyRound}>
          <div className="api-key-list">
            <p>
              工作台成员可查看并复制完整 Key。仅平台管理员可创建和删除 Key。
              调用时使用环境变量 <code>PILAS_API_KEY</code>。
            </p>
            <ResourceFeedback {...tokens} />
            {tokens.value?.length === 0 && (
              <EmptyState icon={KeyRound} title="暂无 API Key" />
            )}
            {Boolean(tokens.value?.length) && (
              <div className="table-scroll">
                <table className="collection-table">
                  <thead>
                    <tr>
                      <th>名称</th>
                      <th>API Key</th>
                      <th>创建时间</th>
                      <th>到期时间</th>
                      {canManage && <th>操作</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {tokens.value?.map((token) => (
                      <tr key={token.id}>
                        <td>
                          <span>{token.name}</span>
                          <small className="muted">
                            ID · {token.id.slice(-8)}
                          </small>
                        </td>
                        <td>
                          <KeyValue token={token} />
                        </td>
                        <td>{recordingTime(token.created_at)}</td>
                        <td>{recordingTime(token.expires_at)}</td>
                        {canManage && (
                          <td>
                            <button
                              className="key-delete"
                              aria-haspopup="dialog"
                              onClick={() =>
                                setRevoking({ id: token.id, name: token.name })
                              }
                            >
                              <Trash2 size={14} aria-hidden />
                              删除
                            </button>
                          </td>
                        )}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </CollectionPanel>
      </section>
      {canManage && issuing && (
        <Modal
          title={secret ? "API Key 已生成" : "生成 API Key"}
          busy={task.busy}
          onClose={closeIssue}
        >
          {secret ? (
            <>
              <div className="token-result" role="status">
                <p>
                  可随时回到此页复制。请通过密钥管理工具注入环境变量
                  PILAS_API_KEY，勿写入代码。
                </p>
                <CodeBlock
                  language="PILAS_API_KEY"
                  label="复制 API Key"
                  code={secret}
                />
              </div>
              <div className="modal-actions">
                <button className="primary" onClick={closeIssue}>
                  完成
                </button>
              </div>
            </>
          ) : (
            <form className="modal-form token-form" onSubmit={submit}>
              <label>
                API Key 名称
                <input name="name" required maxLength={80} data-initial-focus />
              </label>
              <label>
                有效期
                <select
                  value={duration}
                  onChange={(event) => setDuration(event.target.value)}
                >
                  {[7, 30, 90, 180, 365].map((days) => (
                    <option key={days} value={days}>
                      {days} 天
                    </option>
                  ))}
                  <option value="custom">自定义天数</option>
                </select>
              </label>
              {duration === "custom" && (
                <label>
                  有效天数（1–3650）
                  <input
                    type="number"
                    name="days"
                    min={1}
                    max={3650}
                    required
                  />
                </label>
              )}
              {task.error && <Feedback kind="error">{task.error}</Feedback>}
              <div className="modal-actions">
                <button type="button" disabled={task.busy} onClick={closeIssue}>
                  取消
                </button>
                <button className="primary" disabled={task.busy}>
                  {task.busy ? "正在生成…" : "生成 API Key"}
                </button>
              </div>
            </form>
          )}
        </Modal>
      )}
      {canManage && revoking && (
        <ConfirmDialog
          title="删除 API Key？"
          description={
            "删除「" +
            revoking.name +
            "」（ID · " +
            revoking.id.slice(-8) +
            "）后，这把 Key 将立即失效。使用它的程序将无法继续调用。其他 Key 不受影响。此操作无法撤销。"
          }
          label="确认删除"
          onClose={() => setRevoking(undefined)}
          onConfirm={async () => {
            await revokeToken(revoking.id);
            tokens.retry();
          }}
        />
      )}
    </>
  );
}
