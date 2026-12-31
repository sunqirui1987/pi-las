/** 共用录制目录的手填、浏览与校验反馈，保持登记和编辑的目录规则一致。 */
import { useId } from "react";
import type {
  DatasetLocation,
  DirectoryCheck,
} from "../../adapters/datasets/datasets";
import { formatLabel } from "./dataset-metadata";
import { Feedback } from "../../components/feedback";
import {
  DatasetDirectoryPicker,
  locationLabel,
} from "./dataset-directory-picker";
import type {
  DirectoryReadState,
  RecordingDirectorySource,
} from "./recording-directory";

/** 手填路径与目录浏览汇入同一个选择，浏览过程不改变表单。 */
export function RecordingDirectoryField({
  root,
  selected,
  relativePath,
  entered,
  listChildren,
  checkAvailable,
  onPathChange,
  onSelect,
}: {
  root: DatasetLocation;
  selected?: DatasetLocation;
  relativePath: string;
  entered?: DatasetLocation;
  /** 读取本层可浏览的子目录。 */
  listChildren: RecordingDirectorySource["listChildren"];
  checkAvailable: boolean;
  /** 输入变更使旧预检失效。 */
  onPathChange: (path: string) => void;
  /** 确认位置并校验。 */
  onSelect: (location: DatasetLocation) => void;
}) {
  const id = useId();
  const location = selected ?? entered;
  const canCheck = entered && checkAvailable && !selected;
  return (
    <div className="dataset-import-field dataset-import-full">
      <label htmlFor={id}>录制目录</label>
      <DatasetDirectoryPicker
        key={JSON.stringify([root.connection_id, root.bucket, root.prefix])}
        root={root}
        selected={selected}
        listChildren={listChildren}
        onSelect={onSelect}
      >
        <input
          id={id}
          placeholder={
            selected && !relativePath ? "已选授权根目录" : "例如：project1/"
          }
          autoComplete="off"
          spellCheck={false}
          value={relativePath}
          aria-describedby={id + "-hint"}
          aria-invalid={relativePath !== "" && !entered}
          onChange={(event) => onPathChange(event.target.value)}
          onKeyDown={(event) => {
            if (
              canCheck &&
              event.key === "Enter" &&
              !event.nativeEvent.isComposing
            ) {
              event.preventDefault();
              onSelect(entered);
            }
          }}
        />
        {canCheck && (
          <button type="button" onClick={() => onSelect(entered)}>
            校验目录
          </button>
        )}
      </DatasetDirectoryPicker>
      <p id={id + "-hint"} className="dataset-import-hint">
        {location
          ? "完整位置：" + locationLabel(location)
          : "输入 " +
            root.prefix +
            " 下的相对路径。本地录制请先按原目录结构上传。"}
      </p>
      {relativePath && !entered && (
        <Feedback kind="error">
          请输入授权根下的相对目录，不要使用网址、绝对路径、空目录段、反斜线或 .
          和 ..。
        </Feedback>
      )}
    </div>
  );
}

/** 校验反馈只读取展示所需的结果，不依赖目录草稿 Hook。 */
type DirectoryCheckStatus = Pick<
  DirectoryReadState<DirectoryCheck>,
  "loading" | "error" | "value"
>;

/** 展示所选位置的预检，修订变化后允许重新验证。 */
export function DirectoryStatus({
  checked,
  onRecheck,
}: {
  checked: DirectoryCheckStatus;
  /** 按同一位置重新预检。 */
  onRecheck: () => void;
}) {
  if (checked.loading) {
    return <Feedback kind="loading">正在校验录制目录…</Feedback>;
  }
  if (checked.error) {
    return (
      <Feedback
        kind="error"
        action={
          <button type="button" onClick={onRecheck}>
            重新校验
          </button>
        }
      >
        {checked.error}
      </Feedback>
    );
  }
  if (!checked.value) {
    return null;
  }
  return (
    <div className="dataset-directory-check" role="status">
      <div>
        {checked.value.files
          ? "校验通过 · " +
            formatLabel(checked.value.format) +
            " · " +
            checked.value.files +
            " 个文件"
          : "校验通过 · 视频录制 · " +
            checked.value.episodes +
            " 条 Episode · " +
            checked.value.cameras +
            " 个相机"}
        {checked.value.detail && (
          <div className="muted">
            {(checked.value.files ?? 0) > 1 &&
            !checked.value.detail.startsWith("ROS 2 清单")
              ? "首文件 · "
              : ""}
            {checked.value.detail}
          </div>
        )}
      </div>
      <button type="button" onClick={onRecheck}>
        重新校验
      </button>
    </div>
  );
}
