"use client";

/** 从对应入口登记录制或绑定目录。 */
import Link from "next/link";
import { useId, useState } from "react";
import {
  type Dataset,
  type DatasetLocation,
} from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useAccount } from "../accounts/session-boundary";
import { locationLabel } from "./dataset-directory-picker";
import {
  DirectoryStatus,
  RecordingDirectoryField,
} from "./recording-directory-field";
import { consoleRecordingSource } from "./recording-directory";
import { useRecordingDirectory } from "./use-recording-directory";
import { useDatasetImport } from "./use-dataset-import";
import "./dataset-import.css";

/** 已确认的目录不随浏览中的路径移动。 */
export function DatasetImportDialog({
  onClose,
  binding,
  onBound,
}: {
  onClose: () => void;
  binding?: Dataset;
  onBound?: () => void;
}) {
  const formId = useId();
  const account = useAccount();
  const action = useDatasetImport(onBound);
  const [name, setName] = useState("");
  const [editedName, setEditedName] = useState(false);
  const [skip, setSkip] = useState(false);
  const recording = useRecordingDirectory(consoleRecordingSource, {
    kind: "new",
    enabled: !skip,
  });
  const locations = recording.locations;
  const roots = locations.value?.items ?? [];
  const root = recording.root;
  const directory = recording.binding;
  const directoryReady = Boolean(directory);
  const storageReady = skip || directoryReady;
  const enabled = Boolean(
    binding ? directoryReady : name.trim() && storageReady,
  );
  const locationLabelText = "录制来源";
  const submitLabel = binding ? "绑定目录" : "登记录制";

  /** 浏览选择和手填校验共用同一个目录状态。 */
  function selectDirectory(location: DatasetLocation) {
    recording.selectDirectory(location);
    if (!editedName) {
      setName(
        location.prefix.slice(0, -1).split("/").at(-1)?.slice(0, 120) ?? "",
      );
    }
    action.reset();
  }

  /** 只发送目录引用；目录登记附带最近一次有效预检。 */
  function submit() {
    if (!enabled) return;
    if (binding) {
      if (!directory) return;
      void action.submit({
        mode: "binding",
        id: binding.dataset_id,
        input: directory,
      });
      return;
    }
    const base = { name: name.trim() };
    if (skip) {
      void action.submit({ mode: "directory", input: base });
      return;
    }
    if (!directory) return;
    void action.submit({
      mode: "directory",
      input: { ...base, ...directory },
    });
  }

  return (
    <Modal
      title={submitLabel}
      description={
        binding
          ? `为「${binding.name}」选择已有的 LeRobot V3 录制根目录。`
          : "引用七牛存储中的 LeRobot V3 录制，保留原目录结构。"
      }
      onClose={onClose}
      busy={action.busy}
      className="dataset-import-dialog"
      footer={
        <>
          <button type="button" disabled={action.busy} onClick={onClose}>
            取消
          </button>
          <button
            type="submit"
            form={formId}
            className="primary"
            disabled={action.busy || !enabled}
          >
            {action.busy ? "正在保存…" : submitLabel}
          </button>
        </>
      }
    >
      <form
        id={formId}
        className="dataset-import-form"
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <fieldset disabled={action.busy} className="dataset-import-fields">
          {!binding && (
            <>
              <label className="dataset-import-field dataset-import-full">
                数据集名称
                <input
                  data-initial-focus
                  required
                  maxLength={120}
                  placeholder="例如：桌面抓取"
                  value={name}
                  onChange={(event) => {
                    setName(event.target.value);
                    setEditedName(true);
                    action.reset();
                  }}
                />
              </label>
            </>
          )}
          {!binding && (
            <label className="dataset-import-skip dataset-import-full">
              <input
                type="checkbox"
                checked={skip}
                onChange={(event) => {
                  setSkip(event.target.checked);
                  recording.clearDirectory();
                  action.reset();
                }}
              />
              暂不绑定目录
            </label>
          )}
          {!skip && (
            <>
              <label className="dataset-import-field dataset-import-full">
                {locationLabelText}
                <select
                  value={root?.connection_id ?? ""}
                  disabled={roots.length === 0}
                  onChange={(event) => {
                    recording.selectRoot(event.target.value);
                    if (!editedName) setName("");
                    action.reset();
                  }}
                >
                  {!root && (
                    <option value="">
                      {locations.loading
                        ? "正在读取…"
                        : roots.length
                          ? "请选择存储位置"
                          : "暂无可选位置"}
                    </option>
                  )}
                  {roots.map((item) => (
                    <option key={item.connection_id} value={item.connection_id}>
                      {locationLabel(item)}
                    </option>
                  ))}
                </select>
              </label>
              <ResourceFeedback {...locations} />
              {locations.value && roots.length === 0 && (
                <p className="dataset-import-hint">
                  暂无可用的{locationLabelText}。
                  {account.role === "platform_admin" ? (
                    <Link href="/admin/storage">前往存储管理配置</Link>
                  ) : (
                    "请联系管理员在存储管理中配置。"
                  )}
                </p>
              )}
              {root && (
                <>
                  <RecordingDirectoryField
                    root={root}
                    selected={recording.selected}
                    relativePath={recording.path}
                    entered={recording.entered}
                    listChildren={recording.listChildren}
                    checkAvailable
                    onPathChange={(path) => {
                      recording.editPath(path);
                      action.reset();
                    }}
                    onSelect={selectDirectory}
                  />
                  {recording.candidate && (
                    <DirectoryStatus
                      checked={recording.checked}
                      onRecheck={() => {
                        recording.checked.retry();
                        action.reset();
                      }}
                    />
                  )}
                </>
              )}
            </>
          )}
          {skip ? (
            <p className="dataset-import-hint">
              可以稍后从详情绑定。绑定后才能预览。
            </p>
          ) : (
            <details className="dataset-import-full dataset-upload-guide">
              <summary>本地录制怎么上传？</summary>
              <ol>
                <li>在七牛对象存储控制台打开录制来源对应的空间和前缀。</li>
                <li>
                  给这份录制取一个子目录名，例如 <code>project1/</code>。
                  将本地录制根中的 <code>meta/</code>、<code>data/</code> 和{" "}
                  <code>videos/</code> 按原结构上传到这个子目录，不用打包。
                </li>
                <li>
                  回到这里输入 <code>project1/</code>
                  ，校验后登记。以所选录制来源为准，例如{" "}
                  <code>pi-las-input / input/project1/meta/info.json</code>。
                </li>
              </ol>
              <a
                href="https://github.com/sunqirui1987/pi-las/blob/main/data/README.md#upload-to-kodo"
                target="_blank"
                rel="noreferrer"
              >
                查看目录结构和 qshell 上传命令（新窗口）
              </a>
            </details>
          )}
        </fieldset>
        {action.error && <Feedback kind="error">{action.error}</Feedback>}
      </form>
    </Modal>
  );
}
