"use client";

import Link from "next/link";
import { HardDrive, Plus } from "lucide-react";
import { useState } from "react";
import {
  listConnections,
  setConnectionDisabled,
  type Grant,
} from "../../adapters/admin/admin";
import { CollectionPanel } from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { StorageConnectionEditor } from "./storage-connection-editor";

/** 平台管理员统一配置共享存储连接。 */
export function StorageDirectory() {
  const settings = useResource(listConnections);
  const [editor, setEditor] = useState<{ resultOnly: boolean; item?: Grant }>();
  const [confirmation, setConfirmation] = useState<Grant>();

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
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {connections.map((connection) => (
                      <tr key={connection.id}>
                        <td>{connection.bucket}</td>
                        <td>{connection.prefix}</td>
                        <td>{connection.disabled ? "已停用" : "已启用"}</td>
                        <td>
                          <div className="storage-actions">
                            <button
                              onClick={() =>
                                setEditor({
                                  resultOnly: isResult,
                                  item: connection,
                                })
                              }
                            >
                              配置
                            </button>
                            <button onClick={() => setConfirmation(connection)}>
                              {connection.disabled ? "启用" : "停用"}
                            </button>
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
        <StorageConnectionEditor
          item={editor.item}
          resultOnly={editor.resultOnly}
          onClose={() => setEditor(undefined)}
          onSaved={() => {
            setEditor(undefined);
            settings.refresh();
          }}
        />
      )}
      {confirmation && (
        <ConfirmDialog
          title="更改存储连接状态"
          description={confirmation.bucket + "/" + confirmation.prefix}
          label="确认修改"
          onClose={() => setConfirmation(undefined)}
          onConfirm={async () => {
            await setConnectionDisabled(
              confirmation.id,
              !confirmation.disabled,
            );
            settings.refresh();
          }}
        />
      )}
    </div>
  );
}
