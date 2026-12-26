/** 在表单内逐层浏览源目录，浏览路径与最终选择分别保存。 */
import { ChevronRight, Folder, FolderOpen } from "lucide-react";
import { useId, useLayoutEffect, useRef, useState } from "react";
import type { DatasetLocation } from "../../adapters/datasets/datasets";
import { Feedback } from "../../components/feedback";
import type { RecordingDirectorySource } from "./recording-directory";
import { useDirectoryPages } from "./use-directory-pages";

/** 只显示连接所对应的空间和授权前缀。 */
export function locationLabel(location: DatasetLocation) {
  return location.bucket + " / " + location.prefix;
}

/** 展开时可返回授权根；确认前不改变已选目录。 */
export function DatasetDirectoryPicker({
  root,
  selected,
  listChildren,
  onSelect,
}: {
  root: DatasetLocation;
  selected?: DatasetLocation;
  listChildren: RecordingDirectorySource["listChildren"];
  onSelect: (location: DatasetLocation) => void;
}) {
  const id = useId();
  const launcher = useRef<HTMLButtonElement>(null);
  const currentCrumb = useRef<HTMLButtonElement>(null);
  const [browsing, setBrowsing] = useState<string>();
  const path = browsing ?? root.prefix;
  const segments = path.slice(root.prefix.length).split("/").filter(Boolean);

  // 换层会卸载原目录按钮，将键盘焦点移到新路径的面包屑。
  useLayoutEffect(() => {
    if (browsing !== undefined) currentCrumb.current?.focus();
  }, [browsing]);

  /** 收起浏览面板时把焦点还给当前操作按钮。 */
  function close() {
    setBrowsing(undefined);
    launcher.current?.focus();
  }

  return (
    <div className="dataset-import-folder-field">
      <div className="dataset-folder-card">
        <FolderOpen size={21} aria-hidden />
        <div className="dataset-folder-copy">
          <strong>{selected ? locationLabel(selected) : "未选择目录"}</strong>
          <span>选择包含 meta、data 和 videos 的录制根目录。</span>
        </div>
        <button
          ref={launcher}
          type="button"
          aria-expanded={browsing !== undefined}
          aria-controls={id}
          onClick={() => {
            if (browsing !== undefined) close();
            else setBrowsing(selected?.prefix ?? root.prefix);
          }}
        >
          {browsing !== undefined
            ? "收起目录"
            : selected
              ? "更换目录"
              : "浏览目录"}
        </button>
      </div>
      {browsing !== undefined && (
        <div className="dataset-directory-browser" id={id}>
          <nav aria-label="目录层级" className="dataset-directory-breadcrumbs">
            <button
              ref={segments.length === 0 ? currentCrumb : undefined}
              type="button"
              aria-current={segments.length === 0 ? "location" : undefined}
              onClick={() => setBrowsing(root.prefix)}
            >
              授权根目录
            </button>
            {segments.map((segment, index) => {
              const prefix =
                root.prefix + segments.slice(0, index + 1).join("/") + "/";
              return (
                <button
                  ref={prefix === path ? currentCrumb : undefined}
                  type="button"
                  key={prefix}
                  aria-current={prefix === path ? "location" : undefined}
                  onClick={() => setBrowsing(prefix)}
                >
                  <ChevronRight size={14} aria-hidden /> {segment}
                </button>
              );
            })}
          </nav>
          <DirectoryChildren
            key={path}
            location={{ ...root, prefix: path }}
            listChildren={listChildren}
            onNavigate={setBrowsing}
          />
          <div className="dataset-directory-actions">
            <button
              type="button"
              onClick={() => {
                onSelect({ ...root, prefix: path });
                close();
              }}
            >
              使用此目录
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

/** 当前路径内容独立挂载，上一层的翻页结果不能覆盖新路径。 */
function DirectoryChildren({
  location,
  listChildren,
  onNavigate,
}: {
  location: DatasetLocation;
  listChildren: RecordingDirectorySource["listChildren"];
  onNavigate: (path: string) => void;
}) {
  const page = useDirectoryPages(location, listChildren);
  if (page.first.loading)
    return <Feedback kind="loading">正在读取子目录…</Feedback>;
  if (page.first.error)
    return (
      <Feedback
        kind="error"
        action={
          <button type="button" onClick={page.first.retry}>
            重试读取目录
          </button>
        }
      >
        {page.first.error}
      </Feedback>
    );
  return (
    <>
      {page.prefixes.length > 0 ? (
        <ul className="dataset-directory-children" aria-label="子目录">
          {page.prefixes.map((prefix) => (
            <li key={prefix}>
              <button type="button" onClick={() => onNavigate(prefix)}>
                <Folder size={16} aria-hidden />
                <span>{prefix.slice(location.prefix.length, -1)}</span>
                <ChevronRight size={16} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="dataset-import-hint">
          当前页没有子目录，仍可选择此目录进行校验。
        </p>
      )}
      {page.error && <Feedback kind="error">{page.error}</Feedback>}
      {page.marker && (
        <button
          type="button"
          disabled={page.busy}
          onClick={() => void page.loadMore()}
        >
          {page.busy
            ? "正在加载…"
            : page.error
              ? "重试加载更多"
              : "加载更多目录"}
        </button>
      )}
    </>
  );
}
