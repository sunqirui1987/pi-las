"use client";

import Link from "next/link";
import { Archive, HardDrive, Plus } from "lucide-react";
import { useState } from "react";
import {
  listConnections,
  setConnectionDisabled,
  type Grant,
  type StoragePurpose,
} from "../../adapters/admin/admin";
import { CollectionPanel } from "../../components/collection-panel";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { EmptyState } from "../../components/feedback";
import { PageHeading } from "../../components/page-heading";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { StorageConnectionEditor } from "./storage-connection-editor";

/** 存储管理两组连接共用的用途名称和空状态引导。 */
const sections = {
  recording: {
    title: "录制来源",
    icon: HardDrive,
    empty: "授权包含机器人录制的目录。",
  },
  result: {
    title: "结果存储",
    icon: Archive,
    empty: "添加用于保存采集分片、LeRobot 文件和导出结果的七牛目录。",
  },
};

/** 弹窗固定连接用途，新增时由列表区块指定。 */
type StorageEdit = { purpose: StoragePurpose; item?: Grant };

/** 平台管理员统一配置录制来源和结果存储。 */
export function StorageDirectory() {
  const settings = useResource(listConnections);
  const [editor, setEditor] = useState<StorageEdit>();
  const [confirmation, setConfirmation] = useState<Grant>();

  /** 启停已选连接，成功后刷新列表；失败由确认弹窗展示。 */
  async function changeStatus(connection: Grant) {
    await setConnectionDisabled(connection.id, !connection.disabled);
    settings.refresh();
  }

  return (
    <div className="admin-workspace">
      <PageHeading
        title="存储管理"
        description="录制来源只读。请启用一个可读写的七牛结果根，系统在根下创建 input/raw/、input/record/、output/workflow/ 和 output/train/，工作流与训练共用原视频。"
        action={<Link href="/datasets">前往数据集</Link>}
      />
      <ResourceFeedback {...settings} />
      <StorageSection
        purpose="recording"
        connections={settings.value}
        onEdit={setEditor}
        onStatus={setConfirmation}
      />
      <StorageSection
        purpose="result"
        connections={settings.value}
        onEdit={setEditor}
        onStatus={setConfirmation}
      />
      {editor && (
        <StorageConnectionEditor
          purpose={editor.purpose}
          title={sections[editor.purpose].title}
          item={editor.item}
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
          onConfirm={() => changeStatus(confirmation)}
        />
      )}
    </div>
  );
}

/** 列表只展示同用途连接，并将管理员操作交给页面处理。 */
function StorageSection({
  purpose,
  connections,
  onEdit,
  onStatus,
}: {
  purpose: StoragePurpose;
  connections?: Grant[];
  /** 打开当前用途的新增或配置弹窗。 */
  onEdit: (editor: StorageEdit) => void;
  /** 打开所选连接的启停确认弹窗。 */
  onStatus: (item: Grant) => void;
}) {
  const { title, icon, empty } = sections[purpose];
  const items = connections?.filter(
    (connection) => connection.purpose === purpose,
  );
  return (
    <CollectionPanel
      title={title}
      icon={icon}
      filters={
        <button className="primary" onClick={() => onEdit({ purpose })}>
          <Plus size={16} aria-hidden />
          添加{title}
        </button>
      }
    >
      {purpose === "result" && (
        <p className="storage-hint">
          在结果数据集详情页选择此目录，即可导出并核验 LeRobot 文件。
        </p>
      )}
      {items?.length === 0 && (
        <EmptyState
          icon={icon}
          title={"尚未配置" + title}
          description={empty}
        />
      )}
      {items && items.length > 0 && (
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
              {items.map((connection) => (
                <tr key={connection.id}>
                  <td>{connection.bucket}</td>
                  <td>{connection.prefix}</td>
                  <td>{connection.disabled ? "已停用" : "已启用"}</td>
                  <td>
                    <div className="storage-actions">
                      <button
                        onClick={() => onEdit({ purpose, item: connection })}
                      >
                        配置
                      </button>
                      <button onClick={() => onStatus(connection)}>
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
}
