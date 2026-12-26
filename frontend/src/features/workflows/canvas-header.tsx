/** 画布顶部显示流程身份和运行入口；名称编辑不修改图。 */
import { useState, type MouseEvent } from "react";
import { ArrowLeft, Check, History, Pencil, Play, X } from "lucide-react";
import { useTask } from "../shared/use-task";

/** 展示服务端确认状态，并支持键盘提交或取消改名。 */
export function CanvasHeader({
  name,
  revision,
  version,
  status,
  renameDisabled,
  publishDisabled,
  publishing,
  onLeave,
  onRename,
  onPublish,
  onRun,
  onRunHistory,
}: {
  name: string;
  revision: number;
  version: number;
  status: string;
  renameDisabled: boolean;
  publishDisabled: boolean;
  publishing: boolean;
  onLeave: (event: MouseEvent<HTMLAnchorElement>) => void;
  onRename: (name: string) => Promise<void>;
  onPublish: () => void;
  onRun: () => void;
  onRunHistory: () => void;
}) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(name);
  const task = useTask();
  const title = value.trim();
  const canRename =
    title !== "" && title !== name && !task.busy && !renameDisabled;

  return (
    <header className="editor-header">
      <div className="canvas-identity">
        <a
          className="canvas-icon canvas-back"
          href="/workflows"
          aria-label="返回工作流"
          title="返回工作流"
          onClick={onLeave}
        >
          <ArrowLeft size={18} aria-hidden />
        </a>
        {editing ? (
          <form
            className="canvas-title-form"
            onSubmit={(event) => {
              event.preventDefault();
              if (!canRename) return;
              void task.run(async () => {
                await onRename(title);
                setEditing(false);
              });
            }}
            onKeyDown={(event) => {
              if (event.key === "Escape" && !task.busy) setEditing(false);
            }}
          >
            <input
              autoFocus
              aria-label="工作流名称"
              maxLength={160}
              disabled={task.busy}
              value={value}
              onChange={(event) => setValue(event.currentTarget.value)}
            />
            <button
              type="submit"
              className="canvas-icon"
              aria-label="确认改名"
              disabled={!canRename}
            >
              <Check size={15} aria-hidden />
            </button>
            <button
              type="button"
              className="canvas-icon"
              aria-label="取消改名"
              disabled={task.busy}
              onClick={() => setEditing(false)}
            >
              <X size={15} aria-hidden />
            </button>
            {task.error && (
              <span role="alert" className="canvas-title-error">
                {task.error}
              </span>
            )}
          </form>
        ) : (
          <h1>
            <button
              type="button"
              title="重命名工作流"
              className="canvas-title"
              disabled={renameDisabled}
              onClick={() => {
                task.clearError();
                setValue(name);
                setEditing(true);
              }}
            >
              <span>{name}</span>
              <Pencil size={13} aria-hidden />
            </button>
          </h1>
        )}
        <span className="muted canvas-sync" role="status">
          {status} · 修订 {revision}
        </span>
        {version > 0 && <span className="pill">v{version}</span>}
      </div>
      <div className="canvas-actions">
        <button
          type="button"
          className="canvas-run-history"
          aria-haspopup="dialog"
          onClick={onRunHistory}
        >
          <History size={15} aria-hidden /> 运行记录
        </button>
        <button
          type="button"
          className="canvas-run-toggle"
          aria-haspopup="dialog"
          disabled={!version}
          title={version ? "运行已保存版本" : "请先保存版本"}
          onClick={onRun}
        >
          <Play size={15} fill="currentColor" aria-hidden /> 运行
        </button>
        <button
          type="button"
          className="canvas-release"
          disabled={publishDisabled}
          onClick={onPublish}
        >
          {publishing ? "正在保存版本…" : "保存版本"}
        </button>
      </div>
    </header>
  );
}
