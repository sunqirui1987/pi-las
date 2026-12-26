/** 维护登记、绑定和换绑共用的目录草稿与校验修订。 */
import { useCallback, useState } from "react";
import type {
  DatasetFormat,
  DatasetLocation,
  DirectoryBinding,
  DirectoryCheck,
} from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";
import {
  containsDirectory,
  parseRelativeDirectory,
  sameDirectory,
  type DirectoryReadState,
  type RecordingDirectorySource,
} from "./recording-directory";

/** 换绑必须携带原位置；登记和首次绑定可在未启用目录时跳过校验。 */
type DirectoryMode =
  | { kind: "new"; enabled: boolean }
  | { kind: "edit"; original: DatasetLocation };

/** 手填路径不等于已选择位置；只有主动校验或浏览确认才固定位置。 */
type DirectoryDraft = {
  rootID: string;
  path: string;
  selected?: DatasetLocation;
};

/** 表单可用的录制目录状态和操作；只有有效的预检才产生绑定请求。 */
export interface RecordingDirectoryState {
  locations: DirectoryReadState<{ items: DatasetLocation[] }>;
  roots: DatasetLocation[];
  root?: DatasetLocation;
  path: string;
  entered?: DatasetLocation;
  selected?: DatasetLocation;
  candidate?: DatasetLocation;
  checked: DirectoryReadState<DirectoryCheck>;
  binding?: DirectoryBinding;
  unchanged: boolean;
  /** 按当前浏览位置和游标读取子目录，不改变表单选中的目录。 */
  listChildren: RecordingDirectorySource["listChildren"];
  /** 切换来源时作废路径及修订；选择原来源时恢复原目录。 */
  selectRoot(rootID: string): void;
  /** 修改相对路径并作废旧预检；输入本身不会确认该目录。 */
  editPath(path: string): void;
  /** 只接受所选来源下的位置，确认后按当前格式发起预检。 */
  selectDirectory(location: DatasetLocation): void;
  /** 保留已选来源，清除目录及对应校验状态。 */
  clearDirectory(): void;
}

/** 清除过期校验，只有当前来源、位置和格式的修订可提交。 */
export function useRecordingDirectory(
  source: RecordingDirectorySource,
  mode: DirectoryMode,
  format?: DatasetFormat,
): RecordingDirectoryState {
  const enabled = mode.kind === "edit" || mode.enabled;
  const original = mode.kind === "edit" ? mode.original : undefined;
  const loadRoots = useCallback(
    (signal: AbortSignal) =>
      enabled ? source.listRoots(signal) : Promise.resolve(undefined),
    [enabled, source],
  );
  const locations = useResource(loadRoots);
  const [draft, setDraft] = useState<DirectoryDraft>();
  const roots = locations.value?.items ?? [];
  const originalRoot =
    original && roots.find((root) => containsDirectory(root, original));
  const defaultRoot = original
    ? originalRoot
    : roots.length === 1
      ? roots[0]
      : undefined;
  const root = draft
    ? roots.find((item) => item.connection_id === draft.rootID)
    : defaultRoot;
  const path =
    draft?.path ??
    (original && root ? original.prefix.slice(root.prefix.length) : "");
  const entered = root && parseRelativeDirectory(root, path);
  const picked = draft ? draft.selected : original;
  const selected =
    root && picked && containsDirectory(root, picked) ? picked : undefined;
  const current = selected ?? entered ?? (path === "" ? root : undefined);
  const unchanged = Boolean(
    original && (!draft || (current && sameDirectory(original, current))),
  );
  const candidate = unchanged ? undefined : selected;
  const loadCheck = useCallback(
    (signal: AbortSignal) =>
      candidate && format
        ? source.check(candidate, format, signal)
        : Promise.resolve(undefined),
    [candidate, format, source],
  );
  const checked = useResource(loadCheck);
  const binding: DirectoryBinding | undefined =
    candidate && checked.value
      ? { location: candidate, input_revision: checked.value.input_revision }
      : undefined;

  /** 切换来源后丢弃路径和修订，切回原来源时恢复原目录。 */
  function selectRoot(rootID: string) {
    setDraft(
      rootID === originalRoot?.connection_id ? undefined : { rootID, path: "" },
    );
  }

  /** 手填路径的每次修改都作废之前的确认。 */
  function editPath(path: string) {
    if (root) setDraft({ rootID: root.connection_id, path });
  }

  /** 手填确认和浏览确认走同一套授权范围与预检。 */
  function selectDirectory(location: DatasetLocation) {
    if (!root || !containsDirectory(root, location)) return;
    setDraft({
      rootID: root.connection_id,
      path: location.prefix.slice(root.prefix.length),
      selected: location,
    });
  }

  /** 暂不绑定时保留已选来源，清除目录和校验状态。 */
  function clearDirectory() {
    setDraft((previous) => previous && { rootID: previous.rootID, path: "" });
  }

  return {
    locations,
    roots,
    root,
    path,
    entered,
    selected,
    candidate,
    checked,
    binding,
    unchanged,
    listChildren: source.listChildren,
    selectRoot,
    editPath,
    selectDirectory,
    clearDirectory,
  };
}
