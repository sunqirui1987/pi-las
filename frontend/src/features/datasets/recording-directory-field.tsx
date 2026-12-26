/** 共用录制目录的手填、浏览与校验反馈，保持登记和编辑的目录规则一致。 */
import { useId } from "react";
import type {
  DatasetLocation,
  DirectoryCheck,
} from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import {
  DatasetDirectoryPicker,
  locationLabel,
} from "./dataset-directory-picker";
import { formatLabel } from "./dataset-metadata";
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
  listChildren: RecordingDirectorySource["listChildren"];
  checkAvailable: boolean;
  onPathChange: (path: string) => void;
  onSelect: (location: DatasetLocation) => void;
}) {
  const id = useId();
  return (
    <>
      <div className="dataset-import-field dataset-import-full">
        <label htmlFor={id}>输入目录</label>
        <div className="dataset-directory-entry">
          <input
            id={id}
            placeholder="例如：project1/"
            autoComplete="off"
            spellCheck={false}
            value={relativePath}
            aria-invalid={relativePath !== "" && !entered}
            onChange={(event) => onPathChange(event.target.value)}
          />
          <button
            type="button"
            disabled={!entered || !checkAvailable}
            onClick={() => entered && onSelect(entered)}
          >
            校验目录
          </button>
        </div>
        <p className="dataset-import-hint" aria-live="polite">
          {entered
            ? "完整位置：" + locationLabel(entered)
            : "只填 " + root.prefix + " 下的相对目录。"}
        </p>
        {relativePath && !entered && (
          <Feedback kind="error">
            请输入授权根下的相对目录，不要使用网址、绝对路径、空目录段、反斜线或
            . 和 ..。
          </Feedback>
        )}
      </div>
      <DatasetDirectoryPicker
        key={JSON.stringify([root.connection_id, root.bucket, root.prefix])}
        root={root}
        selected={selected}
        listChildren={listChildren}
        onSelect={onSelect}
      />
    </>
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
  onRecheck: () => void;
}) {
  if (checked.loading)
    return <Feedback kind="loading">正在校验录制目录…</Feedback>;
  if (checked.error)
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
  if (!checked.value) return null;
  return (
    <div className="dataset-directory-check" role="status">
      <span>
        校验通过 · {formatLabel(checked.value.format)} ·{" "}
        {checked.value.episodes} 条 Episode · {checked.value.cameras} 个相机
      </span>
      {checked.value.exceeds_run_limit && (
        <p className="dataset-import-hint">
          录制可登记，但超过正式运行的 32 MiB 整包上限。
        </p>
      )}
      <button type="button" onClick={onRecheck}>
        重新校验
      </button>
    </div>
  );
}
