/** 数据集列表的登记编辑和删除确认。 */
"use client";

import { useId, useState, type FormEvent } from "react";
import type {
  Dataset,
  DatasetLocation,
} from "../../adapters/datasets/datasets";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { Feedback } from "../../components/feedback";
import { RecordingOriginFields, useRecordingOrigin } from "./recording-origin";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { locationLabel } from "./dataset-directory-picker";
import {
  DirectoryStatus,
  RecordingDirectoryField,
} from "./recording-directory-field";
import { RecordingFormat, mismatchedFormat } from "./recording-format";
import { useDatasetSettings } from "./use-dataset-settings";
import { consoleRecordingSource } from "./recording-directory";
import {
  useRecordingDirectory,
  type RecordingDirectoryState,
} from "./use-recording-directory";
import "./dataset-import.css";

/** 选中某一行的编辑或删除操作。 */
export type DatasetAction = { kind: "edit" | "delete"; item: Dataset };

/** 收到写入回执后通知列表刷新。 */
type SettingsProps = {
  item: Dataset;
  onClose: () => void;
  onSaved: () => void;
};

/** 只有已登记录制允许换绑。 */
export function DatasetSettings({
  action,
  onClose,
  onSaved,
}: Omit<SettingsProps, "item"> & { action: DatasetAction }) {
  const { kind, item } = action;
  const props = { item, onClose, onSaved };
  if (kind === "delete") return <DatasetDeleteDialog {...props} />;
  if (!item.is_result && item.source === "KODO" && item.location) {
    return <RecordingSettings {...props} original={item.location} />;
  }
  return <DatasetEditDialog {...props} />;
}

/** 删除登记前确认，存储中的对象保持原样。 */
function DatasetDeleteDialog({ item, onClose, onSaved }: SettingsProps) {
  const { remove } = useDatasetSettings(item.dataset_id);
  return (
    <ConfirmDialog
      title="删除数据集"
      description={
        "确定删除「" +
        (item.display_name || item.name) +
        "」？" +
        (item.is_result
          ? "共享结果及其预览将被移除，原录制和运行记录会保留。"
          : "数据集登记将被移除，存储中的录制会保留。")
      }
      label="确认删除"
      onClose={onClose}
      onConfirm={async () => {
        await remove();
        onSaved();
      }}
    />
  );
}

/** 只有可换绑的录制才读取可选来源。 */
function RecordingSettings({
  original,
  ...props
}: SettingsProps & { original: DatasetLocation }) {
  const directory = useRecordingDirectory(consoleRecordingSource, {
    kind: "edit",
    original,
  });
  const recording = { ...directory, original };
  return <DatasetEditDialog {...props} recording={recording} />;
}

/** 编辑表单在保存时用原位置检测其他成员的并发换绑。 */
type RecordingEdit = RecordingDirectoryState & {
  original: DatasetLocation;
};

/** 保留数据集 ID，名称和新目录在同一请求中保存。 */
function DatasetEditDialog({
  item,
  onClose,
  onSaved,
  recording,
}: SettingsProps & {
  recording?: RecordingEdit;
}) {
  const { save } = useDatasetSettings(item.dataset_id);
  const origin = useRecordingOrigin(item);
  const [name, setName] = useState(item.name);
  const [displayName, setDisplayName] = useState(item.display_name ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const formId = useId();
  const [expected, setExpected] = useState("");
  const actual = recording?.checked.value?.format;
  const mismatch = !recording?.unchanged && mismatchedFormat(expected, actual);
  const enabled =
    !mismatch &&
    !busy &&
    Boolean(name.trim()) &&
    (!recording || recording.unchanged || Boolean(recording.binding));

  /** 编辑失败后保留输入，便于校验新目录后重试。 */
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!enabled) return;
    setBusy(true);
    setError("");
    try {
      await save({
        name: name.trim(),
        display_name: displayName.trim(),
        origin: recording?.unchanged ? origin.origin : undefined,
        directory: recording?.binding && {
          ...recording.binding,
          previous_location: recording.original,
          expected_format: expected || undefined,
        },
      });
      onSaved();
      onClose();
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "保存失败，请重试。",
      );
      setBusy(false);
    }
  }

  return (
    <Modal
      title="编辑数据集"
      busy={busy}
      onClose={onClose}
      className="dataset-import-dialog"
      footer={
        <>
          <button type="button" disabled={busy} onClick={onClose}>
            取消
          </button>
          <button
            type="submit"
            form={formId}
            className="primary"
            disabled={!enabled}
          >
            {busy ? "正在保存…" : "保存修改"}
          </button>
        </>
      }
    >
      <form
        id={formId}
        className="dataset-import-form"
        onSubmit={(event) => void submit(event)}
      >
        <fieldset disabled={busy} className="dataset-import-fields">
          <label className="dataset-import-field">
            数据集名称
            <input
              data-initial-focus
              required
              maxLength={120}
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </label>
          <label className="dataset-import-field">
            显示名称（可选）
            <input
              maxLength={120}
              value={displayName}
              onChange={(event) => setDisplayName(event.target.value)}
            />
          </label>
          {recording?.unchanged && (
            <RecordingOriginFields
              device={origin.device}
              time={origin.time}
              onDevice={origin.setDevice}
              onTime={origin.setTime}
            />
          )}
          {recording && !recording.unchanged && (
            <p className="dataset-import-full muted">
              更换目录后清除原设备和录制时间，可在保存后重新补充。
            </p>
          )}
          {item.location && (
            <p className="dataset-import-hint dataset-import-full">
              当前目录：{locationLabel(item.location)}
              {!recording && "（固定）"}
            </p>
          )}
          {recording && !recording.unchanged && (
            <RecordingFormat
              expected={expected}
              actual={actual}
              onChange={(value) => {
                setExpected(value);
                setError("");
              }}
            />
          )}
          {recording && (
            <RecordingEditFields
              recording={recording}
              mismatch={mismatch}
              onChange={() => setError("")}
            />
          )}
        </fieldset>
        {error && <Feedback kind="error">{error}</Feedback>}
      </form>
    </Modal>
  );
}

/** 展示当前授权源；原来源已停用时可选择其他来源。 */
function RecordingEditFields({
  recording,
  mismatch,
  onChange,
}: {
  recording: RecordingEdit;
  mismatch: boolean;
  /** 更新目录后清空上次保存失败的提示。 */
  onChange: () => void;
}) {
  const {
    locations,
    roots,
    root,
    path,
    selected,
    candidate,
    checked,
    entered,
    listChildren,
  } = recording;
  return (
    <>
      <label className="dataset-import-field dataset-import-full">
        录制来源
        <select
          value={root?.connection_id ?? ""}
          disabled={!roots.length}
          onChange={(event) => {
            recording.selectRoot(event.target.value);
            onChange();
          }}
        >
          {!root && (
            <option value="" disabled>
              {locations.loading ? "正在读取…" : "请选择可用的录制来源"}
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
      {locations.value && !roots.length && (
        <p className="dataset-import-hint">
          没有可用的录制来源，暂时只能修改名称。
        </p>
      )}
      {root && (
        <RecordingDirectoryField
          root={root}
          selected={selected}
          relativePath={path}
          entered={entered}
          listChildren={listChildren}
          checkAvailable={!recording.unchanged}
          onPathChange={(value) => {
            recording.editPath(value);
            onChange();
          }}
          onSelect={(location) => {
            recording.selectDirectory(location);
            onChange();
          }}
        />
      )}
      {candidate && !mismatch && (
        <DirectoryStatus
          checked={checked}
          onRecheck={() => {
            checked.retry();
            onChange();
          }}
        />
      )}
      <p className="dataset-import-hint">
        换绑后预览和新运行使用新目录，已提交的运行保留原输入。七牛中的文件不会移动。
      </p>
    </>
  );
}
