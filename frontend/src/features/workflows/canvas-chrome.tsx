/** 深色画布的工具按钮、顶部命令以及添加菜单。 */
import {
  ArrowLeft,
  Check,
  ChevronDown,
  ChevronRight,
  History,
  Layers3,
  LogIn,
  LogOut,
  MoreHorizontal,
  Play,
  Puzzle,
  Save,
  Upload,
  X,
} from "lucide-react";
import Link from "next/link";
import { useState, type ReactNode } from "react";
import type {
  Workflow,
  WorkNodeSummary,
} from "../../adapters/workflows/workflows";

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

/** 画布顶栏放置返回、名称、版本与运行命令，不占据编排区域。 */
export function StudioHeader({
  item,
  name,
  editable,
  busy,
  onName,
  onSave,
}: {
  item?: Workflow;
  name?: string;
  editable?: boolean;
  busy?: boolean;
  /** 更新待保存的工作流名称。 */
  onName?: (name: string) => void;
  /** 保存草稿或发布精确版本。 */
  onSave?: (publish: boolean) => void;
}) {
  const [menu, setMenu] = useState<"more" | "run">();
  const path = "/workflows/" + item?.workflow_id;
  const history = item?.workflow_id && path + "?tab=runs";
  const runnable =
    !!history && !!item?.latest_version && item.execution_enabled;
  const canSave = editable && !!name?.trim() && !busy;
  const caption = item?.version ? "v" + item.version : "草稿";
  return (
    <header
      className="studio-header"
      onKeyDown={(event) => {
        if (event.key === "Escape") setMenu(undefined);
      }}
    >
      <Link
        className="studio-icon studio-back"
        href="/workflows"
        aria-label="返回工作流"
        title="返回工作流"
      >
        <ArrowLeft size={18} />
      </Link>
      <div className="studio-title">
        {editable ? (
          <input
            aria-label="工作流名称"
            placeholder="未命名工作流"
            value={name ?? ""}
            maxLength={80}
            disabled={busy}
            onChange={(event) => onName?.(event.target.value)}
          />
        ) : (
          <h1>{item?.name ?? "工作流画布"}</h1>
        )}
        {item && <span className="studio-version">{caption}</span>}
      </div>
      <div className="studio-head-actions">
        {editable && (
          <CanvasButton
            label={busy ? "正在保存" : "保存草稿"}
            disabled={!canSave}
            onClick={() => onSave?.(false)}
          >
            <Save size={17} />
          </CanvasButton>
        )}
        {item && (
          <div className="studio-run-split">
            {runnable ? (
              <Link href={history} className="studio-run-command">
                <Play size={15} fill="currentColor" />
                运行全部
              </Link>
            ) : (
              <button
                type="button"
                className="studio-run-command"
                disabled
                title={
                  item.latest_version
                    ? "当前环境尚未开放执行"
                    : "发布版本后可运行"
                }
              >
                <Play size={15} fill="currentColor" />
                运行全部
              </button>
            )}
            <CanvasButton
              label="运行选项"
              pressed={menu === "run"}
              onClick={() => setMenu(menu === "run" ? undefined : "run")}
            >
              <ChevronDown size={16} />
            </CanvasButton>
            {menu === "run" && (
              <div
                className="studio-popover studio-header-popover"
                aria-label="运行选项"
              >
                {history && (
                  <Link href={history}>
                    <History size={17} />
                    运行记录
                  </Link>
                )}
                {!runnable && (
                  <p>
                    {item.latest_version
                      ? "当前环境尚未开放运行"
                      : "发布版本后可运行"}
                  </p>
                )}
              </div>
            )}
          </div>
        )}
        {item && (
          <div className="studio-more">
            <CanvasButton
              label="工作流操作"
              pressed={menu === "more"}
              onClick={() => setMenu(menu === "more" ? undefined : "more")}
            >
              <MoreHorizontal size={21} />
            </CanvasButton>
            {menu === "more" && (
              <div
                className="studio-popover studio-header-popover"
                aria-label="工作流操作"
              >
                {editable && (
                  <button
                    type="button"
                    disabled={!canSave}
                    onClick={() => {
                      setMenu(undefined);
                      onSave?.(true);
                    }}
                  >
                    <Upload size={17} />
                    发布版本
                  </button>
                )}
                {item.latest_version > 0 && !item.version && (
                  <Link href={path + "?version=" + item.latest_version}>
                    <Check size={17} />
                    查看已发布 v{item.latest_version}
                  </Link>
                )}
                {!!item.version && item.editable && (
                  <Link href={path}>
                    <Layers3 size={17} />
                    返回草稿
                  </Link>
                )}
                {history && (
                  <Link href={history}>
                    <History size={17} />
                    运行记录
                  </Link>
                )}
                <Link href="/workflows/nodes">
                  <Puzzle size={17} />
                  工作节点库
                </Link>
              </div>
            )}
          </div>
        )}
      </div>
    </header>
  );
}

/** 添加菜单把参考画布的分组交互映射到 PI-LAS 可用的编排资源。 */
export function CanvasPalette({
  library,
  error,
  retry,
  limit,
  onInsert,
  onEndpoint,
  onClose,
}: {
  library: WorkNodeSummary[];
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
  const entries = library.filter(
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
          {!entries.length && !error && <p>没有匹配的已发布工作节点</p>}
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
                  {node.ready ? node.step_count + " 个算子" : "暂不可运行"}
                </small>
              </span>
            </button>
          ))}
          <Link href="/workflows/nodes">打开工作节点库</Link>
        </div>
      )}
    </section>
  );
}
