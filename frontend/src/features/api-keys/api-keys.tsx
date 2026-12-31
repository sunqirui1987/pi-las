/** 展示共享工作台的客户令牌，撤销操作仅对平台管理员开放。 */
"use client";

import { KeyRound } from "lucide-react";
import { useState, type FormEvent } from "react";
import {
  issueToken,
  listTokens,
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

/** 成员可生成 API Key，只有管理员可撤销工作台的凭证。 */
export function ApiKeys() {
  const canRevoke = useAccount().role === "platform_admin";
  const tokens = useResource(listTokens);
  const task = useTask();
  const [issuing, setIssuing] = useState(false);
  const [secret, setSecret] = useState("");
  const [revoking, setRevoking] = useState<{ id: string; name: string }>();

  /** 关闭弹窗即清除明文，重新打开时只显示签发表单。 */
  function closeIssue() {
    setSecret("");
    setIssuing(false);
  }

  /** 签发成功后在当前弹窗内展示一次性明文。 */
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
        description="客户程序使用 API Key 通过 Bearer 认证，提交算子任务并查询结果。"
        action={
          <button
            className="primary"
            type="button"
            aria-haspopup="dialog"
            onClick={() => {
              task.clearError();
              setIssuing(true);
            }}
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
              {canRevoke
                ? "换发时请先更新客户程序，再撤销旧 Key。"
                : "生成后请立即保存 API Key。如需撤销，请联系平台管理员。"}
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
                      <th>用途</th>
                      {canRevoke && <th>操作</th>}
                    </tr>
                  </thead>
                  <tbody>
                    {tokens.value?.map((token) => (
                      <tr key={token.id}>
                        <td>{token.name}</td>
                        <td>客户 API</td>
                        {canRevoke && (
                          <td>
                            <button onClick={() => setRevoking(token)}>
                              撤销 API Key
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
                <p>API Key 仅显示一次，请妥善保存。</p>
                <code>{secret}</code>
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
      {canRevoke && revoking && (
        <ConfirmDialog
          title="撤销 API Key"
          description={"撤销后，「" + revoking.name + "」将立即失效。"}
          label="确认撤销"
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
