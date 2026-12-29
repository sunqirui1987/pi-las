/** 深色画布的工具按钮、顶部命令以及添加菜单。 */
import {
  ArrowLeft,
  ChevronRight,
  History,
  Layers3,
  LogIn,
  LogOut,
  Play,
  Puzzle,
  Save,
  X,
} from "lucide-react";
import Link from "next/link";
import { useState, type ReactNode } from "react";
import type {
  Workflow,
  WorkNodeSummary,
} from "../../adapters/workflows/workflows";

import type { SaveStatus } from "./use-workflow-save";

/** 保存状态用于顶栏提示和键盘读屏。 */
const saveCaption: Record<SaveStatus, string> = {
  saved: "已保存",
  pending: "尚未保存",
  saving: "正在保存…",
  failed: "保存失败",
  conflict: "保存冲突",
};

/** 图标按钮在紧凑工具栏中仍提供名称和键盘焦点。 */
export function CanvasButton({
  label,
  children,
  onClick,
  disabled,
  pressed,
}: {
  label: string;
  children: ReactNode;
  disabled?: boolean;
  pressed?: boolean;
  /** 执行工具栏操作。 */
  onClick: () => void;
}) {
  return (
    <button
      className="studio-icon"
      type="button"
      aria-label={label}
      aria-pressed={pressed}
      title={label}
      onClick={onClick}
      disabled={disabled}
    >
      {children}
    </button>
  );
}

/** 画布顶栏放置返回、名称、保存状态与运行命令，不占据编排区域。 */
export function StudioHeader({
  item,
  name,
  editable,
  busy,
  saveStatus,
  running,
  onNavigate,
  onOpenHistory,
  onName,
  onSave,
  onRun,
  runBusy,
}: {
  item?: Workflow;
  name?: string;
  editable?: boolean;
  busy?: boolean;
  saveStatus?: SaveStatus;
  running?: boolean;
  /** 在离开画布前保护尚未保存的编辑。 */
  onNavigate?: (event: { preventDefault: () => void }) => void;
  /** 在当前画布查看运行记录。 */
  onOpenHistory?: () => void;
  /** 更新待保存的工作流名称。 */
  onName?: (name: string) => void;
  /** 立即保存当前画布。 */
  onSave?: () => void;
  /** 用当前画布中选择的数据集提交运行。 */
  onRun?: () => void;
  runBusy?: boolean;
}) {
  const canSave =
    editable &&
    !!name?.trim() &&
    !busy &&
    !runBusy &&
    saveStatus !== "conflict";

  return (
    <header className="studio-header">
      <Link
        className="studio-icon studio-back"
        href="/workflows"
        aria-label="返回工作流"
        title="返回工作流"
        onNavigate={onNavigate}
      >
        <ArrowLeft size={18} />
      </Link>
      <div className="studio-title">
        <span className="studio-title-label">工作流画布</span>
        {editable ? (
          <input
            aria-label="工作流名称"
            placeholder="未命名工作流"
            value={name ?? ""}
            maxLength={80}
            disabled={runBusy}
            onChange={(event) => onName?.(event.target.value)}
          />
        ) : (
          <h1>{item?.name ?? "工作流画布"}</h1>
        )}
      </div>
      {editable && saveStatus && (
        <span
          className="studio-save-status"
          data-state={saveStatus}
          role="status"
        >
          {saveStatus === "pending" && !name?.trim()
            ? "请填写名称"
            : saveCaption[saveStatus]}
        </span>
      )}
      <div className="studio-head-actions">
        {editable && (
          <CanvasButton
            label={saveStatus === "saving" ? "正在保存" : "保存工作流"}
            disabled={!canSave || saveStatus === "saved"}
            onClick={() => onSave?.()}
          >
            <Save size={17} />
          </CanvasButton>
        )}
        {item && (
          <>
            {onOpenHistory && (
              <button
                type="button"
                className="studio-history-command"
                aria-label="运行记录"
                title="运行记录"
                onClick={onOpenHistory}
              >
                <History size={16} aria-hidden />
                <span>运行记录</span>
              </button>
            )}
            <button
              type="button"
              className="studio-run-command"
              disabled={runBusy}
              onClick={onRun}
            >
              {running ? (
                <History size={15} aria-hidden />
              ) : (
                <Play size={15} fill="currentColor" aria-hidden />
              )}
              {runBusy ? "正在提交…" : running ? "查看运行" : "运行全部"}
            </button>
          </>
        )}
      </div>
    </header>
  );
}

/** 添加菜单把参考画布的分组交互映射到 PI-LAS 可用的编排资源。 */
export function CanvasPalette({
  availableNodes,
  error,
  retry,
  limit,
  onInsert,
  onEndpoint,
  onClose,
}: {
  availableNodes: WorkNodeSummary[];
  error?: string;
  limit: boolean;
  /** 重试加载可插入的节点版本。 */
  retry: () => void;
  /** 插入一个工作节点实例。 */
  onInsert: (node: WorkNodeSummary) => void;
  /** 将视图定位到已有的唯一数据集端点。 */
  onEndpoint: (type: "input" | "output") => void;
  /** 关闭菜单并把焦点交还工具栏。 */
  onClose: () => void;
}) {
  const [group, setGroup] = useState<"nodes" | "io">();
  const [search, setSearch] = useState("");
  const entries = availableNodes.filter(
    (node) =>
      node.version > 0 &&
      node.name.toLowerCase().includes(search.trim().toLowerCase()),
  );
  return (
    <section
      className="studio-palette"
      aria-label="添加节点菜单"
      onKeyDown={(event) => {
        if (event.key === "Escape") onClose();
      }}
    >
      <div className="studio-popover">
        <div className="studio-menu-title">
          <span>添加节点</span>
          <CanvasButton label="关闭添加菜单" onClick={onClose}>
            <X size={15} />
          </CanvasButton>
        </div>
        <button
          type="button"
          aria-expanded={group === "nodes"}
          onClick={() => setGroup(group === "nodes" ? undefined : "nodes")}
        >
          <Puzzle size={18} />
          工作节点
          <ChevronRight size={16} />
        </button>
        <button
          type="button"
          aria-expanded={group === "io"}
          onClick={() => setGroup(group === "io" ? undefined : "io")}
        >
          <Layers3 size={18} />
          输入与输出
          <ChevronRight size={16} />
        </button>
      </div>
      {group === "io" && (
        <div className="studio-popover studio-submenu">
          <button type="button" onClick={() => onEndpoint("input")}>
            <LogIn size={18} />
            输入数据集
          </button>
          <button type="button" onClick={() => onEndpoint("output")}>
            <LogOut size={18} />
            输出数据集
          </button>
        </div>
      )}
      {group === "nodes" && (
        <div className="studio-popover studio-submenu studio-node-picker">
          <input
            aria-label="搜索工作节点"
            placeholder="搜索工作节点"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          {error && (
            <button type="button" onClick={retry}>
              加载失败，重试
            </button>
          )}
          {limit && <p>画布最多包含 12 个工作节点</p>}
          {!entries.length && !error && <p>没有匹配的工作节点</p>}
          {entries.map((node) => (
            <button
              key={node.node_id + ":" + node.version}
              type="button"
              disabled={limit}
              onClick={() => onInsert(node)}
            >
              <Puzzle size={16} />
              <span>
                {node.name}
                <small>
                  v{node.version} ·{" "}
                  {node.ready
                    ? node.step_count + " 个步骤"
                    : node.blocked_by || "暂不可运行"}
                </small>
              </span>
            </button>
          ))}
        </div>
      )}
    </section>
  );
}
