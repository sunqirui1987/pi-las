"use client";

/** 从对应入口登记录制或绑定目录。 */
import Link from "next/link";
import { Cloud, RadioTower, ChevronDown, ArrowUpRight } from "lucide-react";
import { useId, useState } from "react";
import {
  type Dataset,
  type DatasetLocation,
} from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import { RecordingOriginFields, useRecordingOrigin } from "./recording-origin";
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
import { formatLabel } from "./dataset-metadata";
import { useDatasetImport } from "./use-dataset-import";
import "./dataset-import.css";

const recordingFormats = [
  {
    id: "",
    label: "自动识别",
    hint: "",
  },
  {
    id: "LEROBOT_V3",
    label: "LeRobot · 多机位视频",
    hint: "选择包含 meta、data 和 videos 的录制根目录。",
  },
  {
    id: "MCAP",
    label: "MCAP (.mcap)",
    hint: "选择包含 .mcap 文件的目录。ROS 2 录制请保留 metadata.yaml。",
  },
  {
    id: "SQLITE3",
    label: "ROS 2 / SQLite3 (.db3)",
    hint: "选择包含 .db3 文件的目录。请一并上传已有的 metadata.yaml。",
  },
  {
    id: "ROSBAG1",
    label: "ROS 1 bag (.bag)",
    hint: "选择包含已写入索引的 .bag 文件的目录。",
  },
  {
    id: "HDF5",
    label: "HDF5 (.h5 / .hdf5)",
    hint: "选择包含 .h5 或 .hdf5 文件的目录，保留原有层级。",
  },
];

/** 已确认的目录不随浏览中的路径移动。 */
export function DatasetImportDialog({
  onClose,
  binding,
  onBound,
}: {
  /** 取消登记并丢弃草稿。 */
  onClose: () => void;
  binding?: Dataset;
  /** 首次绑定后通知原页面刷新。 */
  onBound?: () => void;
}) {
  const formId = useId();
  const account = useAccount();
  const action = useDatasetImport(onBound);
  const [editedName, setEditedName] = useState<string>();
  const origin = useRecordingOrigin();
  const recording = useRecordingDirectory(consoleRecordingSource, {
    kind: "new",
  });
  const { locations, roots, root } = recording;
  const folder = recording.selected?.prefix.slice(0, -1).split("/").at(-1);
  const name = editedName ?? folder?.slice(0, 120) ?? "";
  const [expected, setExpected] = useState("");
  const emptyRoot = locations.loading ? "正在读取…" : "暂无可选位置";
  const hint = recordingFormats.find((item) => item.id === expected)?.hint;
  const actual = recording.checked.value?.format;
  const mismatch = Boolean(expected && actual && actual !== expected);
  const directory =
    recording.binding && !mismatch
      ? { ...recording.binding, expected_format: expected || undefined }
      : undefined;
  const enabled = Boolean(directory && (binding || name.trim()));
  const title = binding ? "绑定目录" : "新建数据集";
  const submitLabel = binding ? "绑定目录" : "创建数据集";

  /** 浏览选择和手填校验共用同一个目录状态。 */
  function selectDirectory(location: DatasetLocation) {
    recording.selectDirectory(location);
    action.reset();
  }

  /** 云端录制只提交校验通过的目录引用，设备录制统一在采集页登记。 */
  function submit() {
    if (!enabled || !directory) {
      return;
    }
    if (binding) {
      void action.submit({
        mode: "binding",
        id: binding.dataset_id,
        input: directory,
      });
      return;
    }
    void action.submit({
      mode: "directory",
      input: { name: name.trim(), ...directory, origin: origin.origin },
    });
  }

  return (
    <Modal
      title={title}
      description={
        binding ? `为「${binding.name}」选择已有的录制根目录。` : undefined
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
              <div className="dataset-import-source dataset-import-full">
                <strong>
                  <Cloud size={17} aria-hidden />
                  云端目录
                </strong>
                {!action.busy && (
                  <Link
                    href="/capture-api"
                    title="前往数据采集 API，封存后登记数据集"
                  >
                    <RadioTower size={16} aria-hidden />
                    设备采集
                    <ArrowUpRight size={15} aria-hidden />
                  </Link>
                )}
              </div>
              <label className="dataset-import-field dataset-import-full">
                数据集名称
                <input
                  data-initial-focus
                  required
                  maxLength={120}
                  placeholder="例如：桌面抓取"
                  value={name}
                  onChange={(event) => {
                    setEditedName(event.target.value);
                    action.reset();
                  }}
                />
              </label>
            </>
          )}
          <label className="dataset-import-field">
            数据格式
            <select
              value={expected}
              onChange={(event) => {
                setExpected(event.target.value);
                action.reset();
              }}
            >
              {recordingFormats.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.label}
                </option>
              ))}
            </select>
          </label>
          <label className="dataset-import-field">
            录制来源
            <select
              value={root?.connection_id ?? ""}
              disabled={roots.length === 0}
              onChange={(event) => {
                recording.selectRoot(event.target.value);
                action.reset();
              }}
            >
              {!root && (
                <option value="">
                  {roots.length ? "请选择存储位置" : emptyRoot}
                </option>
              )}
              {roots.map((item) => (
                <option key={item.connection_id} value={item.connection_id}>
                  {locationLabel(item)}
                </option>
              ))}
            </select>
          </label>
          {hint && <p className="dataset-import-hint">{hint}</p>}
          <ResourceFeedback {...locations} />
          {locations.value && roots.length === 0 && (
            <p className="dataset-import-hint">
              暂无可用的录制来源。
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
              {mismatch && (
                <Feedback kind="error">
                  目录实际为 {formatLabel(actual)}
                  ，与所选格式不符。请切换数据格式或更换目录。
                </Feedback>
              )}
              {recording.candidate && !mismatch && (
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
          {root && !binding && (
            <details className="dataset-import-full dataset-import-options">
              <summary>
                <ChevronDown size={16} aria-hidden />
                采集设备与录制时间（可选）
              </summary>
              <div className="dataset-import-fields">
                <RecordingOriginFields
                  device={origin.device}
                  time={origin.time}
                  onDevice={(value) => {
                    origin.setDevice(value);
                    action.reset();
                  }}
                  onTime={(value) => {
                    origin.setTime(value);
                    action.reset();
                  }}
                />
              </div>
            </details>
          )}
        </fieldset>
        {action.error && <Feedback kind="error">{action.error}</Feedback>}
      </form>
    </Modal>
  );
}
