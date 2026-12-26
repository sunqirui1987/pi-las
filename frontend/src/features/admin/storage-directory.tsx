"use client";

import Link from "next/link";
import { ExternalLink, HardDrive, Plus } from "lucide-react";
import { useState, type FormEvent } from "react";
import {
  listConnections,
  saveConnection,
  setAutomationRead,
  setConnectionDisabled,
  type Grant,
} from "../../adapters/admin/admin";
import { CollectionPanel } from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { EmptyState, Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { field, useTask } from "../shared/use-task";

/** 平台管理员统一配置共享存储连接。 */
export function StorageDirectory() {
  const settings = useResource(listConnections);
  const task = useTask();
  const [editor, setEditor] = useState<{ resultOnly: boolean; item?: Grant }>();
  const [confirmation, setConfirmation] = useState<{
    item: Grant;
    automation: boolean;
  }>();

  /** 凭证只随写请求提交，配置更新失败时保留表单供重试。 */
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!editor) return;
    const data = new FormData(event.currentTarget);
    void task.run(async () => {
      await saveConnection(
        {
          bucket: field(data, "bucket").trim(),
          prefix: field(data, "prefix").trim(),
          result_only: editor.resultOnly,
          download_origin: field(data, "download_origin").trim(),
          access_key: field(data, "access_key"),
          secret_key: field(data, "secret_key"),
        },
        editor.item?.id,
      );
      setEditor(undefined);
      settings.retry();
    });
  }

  const item = editor?.item;
  const resultOnly = editor?.resultOnly;
  return (
    <div className="admin-workspace">
      <PageHeading
        title="存储管理"
        description="录制来源供成员读取已有数据；结果保存区供工作流保存新数据集。"
        action={<Link href="/datasets">前往数据集</Link>}
      />
      <ResourceFeedback {...settings} />
      {[false, true].map((isResult) => {
        const title = isResult ? "结果保存区" : "录制来源";
        const connections = settings.value?.filter(
          (connection) => connection.result_only === isResult,
        );
        return (
          <CollectionPanel
            key={title}
            title={title}
            icon={HardDrive}
            filters={
              <button
                className="primary"
                onClick={() => {
                  task.clearError();
                  setEditor({ resultOnly: isResult });
                }}
              >
                <Plus size={16} aria-hidden />
                {isResult ? "添加结果保存区" : "添加录制来源"}
              </button>
            }
          >
            {connections?.length === 0 && (
              <EmptyState
                icon={HardDrive}
                title={"尚未配置" + title}
                description={
                  isResult
                    ? "选择与录制来源不重叠的目录。"
                    : "授权包含 LeRobot V3 录制的目录。"
                }
              />
            )}
            {connections && connections.length > 0 && (
              <div className="table-scroll">
                <table className="collection-table" aria-label={title}>
                  <thead>
                    <tr>
                      <th>空间</th>
                      <th>目录</th>
                      <th>状态</th>
                      {!isResult && <th>客户 API 读取</th>}
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {connections.map((connection) => (
                      <tr key={connection.id}>
                        <td>{connection.bucket}</td>
                        <td>{connection.prefix}</td>
                        <td>{connection.disabled ? "已停用" : "已启用"}</td>
                        {!isResult && (
                          <td>
                            {connection.automation_read ? "已授权" : "未授权"}
                          </td>
                        )}
                        <td>
                          <div className="storage-actions">
                            <button
                              onClick={() => {
                                task.clearError();
                                setEditor({
                                  resultOnly: isResult,
                                  item: connection,
                                });
                              }}
                            >
                              配置
                            </button>
                            <button
                              onClick={() =>
                                setConfirmation({
                                  item: connection,
                                  automation: false,
                                })
                              }
                            >
                              {connection.disabled ? "启用" : "停用"}
                            </button>
                            {!connection.result_only && (
                              <button
                                onClick={() =>
                                  setConfirmation({
                                    item: connection,
                                    automation: true,
                                  })
                                }
                              >
                                {connection.automation_read
                                  ? "撤销 API 读取"
                                  : "授权 API 读取"}
                              </button>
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
        );
      })}
      {editor && (
        <Modal
          title={
            (item ? "配置" : "添加") + (resultOnly ? "结果保存区" : "录制来源")
          }
          description={
            item
              ? "可更换下载地址和访问密钥。已保存的用途、空间和目录不可修改。"
              : "在存储控制台中找到要连接的目录，再填写下载地址和访问密钥。"
          }
          busy={task.busy}
          onClose={() => setEditor(undefined)}
        >
          <form onSubmit={submit}>
            <fieldset
              className="admin-settings storage-form"
              disabled={task.busy}
            >
              <section
                className="storage-section"
                aria-labelledby="storage-location-title"
              >
                <div className="storage-section-heading">
                  <h3 id="storage-location-title">存储位置</h3>
                  <a
                    href="https://portal.qiniu.com/kodo/bucket"
                    target="_blank"
                    rel="noreferrer"
                  >
                    打开存储空间管理 <ExternalLink size={14} aria-hidden />
                  </a>
                </div>
                <div className="storage-fields">
                  <div className="storage-field storage-field-wide">
                    <p className="storage-hint">
                      {resultOnly
                        ? "每次控制台运行会在这里分配目录。结果保存区不能与录制来源重叠。"
                        : "成员可浏览或输入此目录下的录制路径。客户 API 读取需单独授权。"}
                    </p>
                  </div>
                  <div className="storage-field">
                    <label>
                      <span>空间</span>
                      <input
                        name="bucket"
                        data-initial-focus={!item || undefined}
                        defaultValue={item?.bucket}
                        readOnly={!!item}
                        placeholder="robot-datasets"
                        aria-describedby="storage-bucket-hint"
                        required
                      />
                    </label>
                    <p id="storage-bucket-hint" className="storage-hint">
                      复制「空间管理」列表里的空间名称。
                    </p>
                  </div>
                  <div className="storage-field">
                    <label>
                      <span>目录前缀</span>
                      <input
                        name="prefix"
                        defaultValue={item?.prefix}
                        readOnly={!!item}
                        placeholder={resultOnly ? "results/" : "recordings/"}
                        aria-describedby="storage-prefix-hint"
                        required
                      />
                    </label>
                    <p id="storage-prefix-hint" className="storage-hint">
                      填空间内的相对目录，末尾加 /，开头不加 /。
                    </p>
                  </div>
                  <div className="storage-field storage-field-wide">
                    <label>
                      <span>HTTPS 下载地址</span>
                      <input
                        name="download_origin"
                        type="url"
                        data-initial-focus={!!item || undefined}
                        defaultValue={item?.download_origin}
                        placeholder="https://my-bucket.s3.cn-south-1.qiniucs.com"
                        aria-describedby="storage-domain-hint"
                        required
                      />
                    </label>
                    <p id="storage-domain-hint" className="storage-hint">
                      可填空间绑定的下载域名，或从「空间概览」复制七牛官方 S3
                      端点。只填 https:// 和主机名，不带路径或参数。
                    </p>
                  </div>
                </div>
              </section>
              <section
                className="storage-section storage-form-divider"
                aria-labelledby="storage-credentials-title"
              >
                <div className="storage-section-heading">
                  <h3 id="storage-credentials-title">访问凭证</h3>
                  <a
                    href="https://portal.qiniu.com/developer/user/key"
                    target="_blank"
                    rel="noreferrer"
                  >
                    打开存储密钥管理 <ExternalLink size={14} aria-hidden />
                  </a>
                </div>
                <p id="storage-credentials-hint" className="storage-hint">
                  {item
                    ? "保存时须重新填写有权访问此空间的同一对 AK 和 SK。已保存的密钥不会显示。"
                    : "在「密钥管理」中复制有权访问此空间的同一对 AK 和 SK。"}
                </p>
                <div className="storage-fields">
                  <label>
                    <span>Access Key</span>
                    <input
                      name="access_key"
                      type="password"
                      autoComplete="off"
                      aria-describedby="storage-credentials-hint"
                      required
                    />
                  </label>
                  <label>
                    <span>Secret Key</span>
                    <input
                      name="secret_key"
                      type="password"
                      autoComplete="new-password"
                      aria-describedby="storage-credentials-hint"
                      required
                    />
                  </label>
                </div>
              </section>
              {task.error && <Feedback kind="error">{task.error}</Feedback>}
              <div className="modal-actions storage-form-divider">
                <button type="button" onClick={() => setEditor(undefined)}>
                  取消
                </button>
                <button className="primary" type="submit">
                  保存连接
                </button>
              </div>
            </fieldset>
          </form>
        </Modal>
      )}
      {confirmation && (
        <ConfirmDialog
          title={
            confirmation.automation
              ? "修改客户 API 读取权限"
              : "更改存储连接状态"
          }
          description={
            confirmation.item.bucket + "/" + confirmation.item.prefix
          }
          label="确认修改"
          onClose={() => setConfirmation(undefined)}
          onConfirm={async () => {
            const connection = confirmation.item;
            if (confirmation.automation) {
              await setAutomationRead(
                connection.id,
                !connection.automation_read,
              );
            } else {
              await setConnectionDisabled(connection.id, !connection.disabled);
            }
            settings.retry();
          }}
        />
      )}
    </div>
  );
}
