/** 展示共享工作台的客户令牌，撤销操作仅对平台管理员开放。 */
"use client";

import { CodeBlock } from "../../components/code-block";
import { recordingTime } from "../../components/recording-time";
import { Copy, Eye, EyeOff, KeyRound, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import {
  issueToken,
  displayTokens,
  restoreToken,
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
function KeyValue({
  token,
  restore,
}: {
  token: DisplayToken;
  /** 仅允许管理员为缺失密文的凭证补存。 */
  restore: () => void;
}) {
  const [hidden, setHidden] = useState(false);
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
        <code>{hidden ? "••••••••••••" : token.secret}</code>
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
  if (token.state === "missing") {
    return (
      <div className="key-value">
        <span className="muted">旧 Key · 需核验</span>
        <button aria-haspopup="dialog" onClick={restore}>
          <Eye size={14} aria-hidden />
          显示
        </button>
      </div>
    );
  }
  return (
    <span className="muted">
      {token.state === "unavailable"
        ? "无法解密，请检查网关密钥备份"
        : "仅创建人和管理员可见"}
    </span>
  );
}

/** 成员可生成 API Key，只有管理员可撤销工作台的凭证。 */
export function ApiKeys() {
  const canRevoke = useAccount().role === "platform_admin";
  const tokens = useResource(displayTokens);
  const task = useTask();
  const [restoring, setRestoring] = useState<DisplayToken>();
  const [issuing, setIssuing] = useState(false);
  const [secret, setSecret] = useState("");
  const [revoking, setRevoking] = useState<{ id: string; name: string }>();

  /** 打开独立的创建表单，不会更改或删除正在使用的 Key。 */
  function openIssue() {
    task.clearError();
    setRestoring(undefined);
    setIssuing(true);
  }

  /** 关闭弹窗即清除明文，重新打开时只显示签发表单。 */
  function closeIssue() {
    setSecret("");
    setIssuing(false);
  }

  /** 提交已有 Key 供服务端比对摘要，失败时不切换当前凭证。 */
  function restore(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!restoring) {
      return;
    }
    const data = new FormData(event.currentTarget);
    void task.run(async () => {
      await restoreToken(restoring.id, field(data, "secret").trim());
      setRestoring(undefined);
      tokens.retry();
    });
  }

  /** 签发后立即展示，同时刷新管理列表。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    void task.run(async () => {
      const result = await issueToken(field(data, "name"));
      setSecret(result.secret);
      tokens.retry();
    });
  }

  return (
    <>
      <PageHeading
        title="API Keys"
        description="工作台通用凭证。设备上传、算子调用和训练取数统一使用 API Key。"
        action={
          <button
            className="primary"
            type="button"
            aria-haspopup="dialog"
            onClick={openIssue}
          >
            <KeyRound size={16} aria-hidden />
            生成 API Key
          </button>
        }
      />
      <section aria-label="API Key 列表">
        <CollectionPanel title="调用凭证" icon={KeyRound}>
          <div className="api-key-list">
            <p>
              创建人和平台管理员可查看并复制完整 Key。调用时使用环境变量{" "}
              <code>PILAS_API_KEY</code>。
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
                      {canRevoke && <th>操作</th>}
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
                          <KeyValue
                            token={token}
                            restore={() => {
                              task.clearError();
                              setRestoring(token);
                            }}
                          />
                        </td>
                        <td>{recordingTime(token.created_at)}</td>
                        {canRevoke && (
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
      {issuing && (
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
      {canRevoke && restoring && (
        <Modal
          title="显示 API Key"
          description={
            "「" +
            restoring.name +
            "」创建时只保存了摘要，无法直接显示。粘贴原 Key 并核验一次，之后即可查看和复制。"
          }
          busy={task.busy}
          onClose={() => setRestoring(undefined)}
        >
          <form onSubmit={restore} className="modal-form">
            <label>
              原 API Key
              <input
                data-initial-focus
                name="secret"
                type="password"
                spellCheck={false}
                autoComplete="off"
                required
                maxLength={1024}
              />
            </label>
            {task.error && <Feedback kind="error">{task.error}</Feedback>}
            <p className="muted">
              找不到原值？
              <button
                className="key-new"
                type="button"
                disabled={task.busy}
                onClick={openIssue}
              >
                生成新 Key
              </button>
              ，原 Key 仍然有效。
            </p>
            <div className="modal-actions">
              <button
                type="button"
                disabled={task.busy}
                onClick={() => setRestoring(undefined)}
              >
                取消
              </button>
              <button className="primary" disabled={task.busy}>
                核验并显示
              </button>
            </div>
          </form>
        </Modal>
      )}
      {canRevoke && revoking && (
        <ConfirmDialog
          title="删除 API Key？"
          description={
            "删除「" +
            revoking.name +
            "」（ID · " +
            revoking.id.slice(-8) +
            "）后，这把 Key 将立即失效。依赖它的采集、算子调用和训练取数会中断。此操作无法撤销。"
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
