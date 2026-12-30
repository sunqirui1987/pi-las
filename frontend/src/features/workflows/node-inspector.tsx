/** 选择节点后显示独立面板，配置与回执分区，运行操作无需滚动即可触达。 */
import { Play, Route, X, SlidersHorizontal, ListChecks } from "lucide-react";
import { useState, type ReactNode } from "react";
import type { Run } from "../../adapters/workflows/workflows";
import { CanvasButton } from "./canvas-chrome";
import { NodeResults } from "./node-results";
import type { NodeProgress } from "./run-status";
import { StatusMark } from "./run-progress";

/** 顶部展示节点状态，中部只滚动内容，底部保留当前节点的运行操作。 */
export function NodeInspector({
  id,
  dataKind,
  name,
  version,
  progress,
  run,
  historical,
  busy,
  blocked,
  startWithResult,
  children,
  onClose,
  onRun,
}: {
  id: string;
  dataKind?: string;
  name: string;
  version?: number;
  progress?: NodeProgress;
  run?: Run;
  historical: boolean;
  busy: boolean;
  blocked?: string;
  startWithResult: boolean;
  children: ReactNode;
  /** 关闭面板，保留当前运行和配置。 */
  onClose: () => void;
  /** 只提交用户选择的局部范围。 */
  onRun: (mode: "node" | "through") => void;
}) {
  const [results, setResults] = useState(startWithResult);
  const work = version !== undefined;
  const kind =
    dataKind ??
    (work
      ? "工作节点 · v" + version
      : id === "input"
        ? "数据来源"
        : "结果发布");
  const showing = work && results && !!run;
  return (
    <aside
      className="studio-inspector"
      aria-label="节点属性"
      onKeyDown={(event) => {
        if (event.key === "Escape") onClose();
      }}
    >
      <div className="studio-inspector-heading">
        <div>
          <span>{kind}</span>
          <h2 title={name}>{name}</h2>
        </div>
        <CanvasButton label="关闭节点属性" onClick={onClose}>
          <X size={17} />
        </CanvasButton>
      </div>
      {work && (
        <div
          className="studio-inspector-tabs"
          role="group"
          aria-label="节点视图"
        >
          <button
            type="button"
            aria-pressed={!showing}
            onClick={() => setResults(false)}
          >
            <SlidersHorizontal size={15} aria-hidden />
            节点配置
          </button>
          <button
            type="button"
            aria-pressed={!!showing}
            disabled={!run}
            onClick={() => setResults(true)}
          >
            <ListChecks size={16} aria-hidden />
            {historical ? "历史结果" : "运行结果"}
          </button>
        </div>
      )}
      <div
        className="studio-inspector-content"
        key={showing ? "results" : "config"}
      >
        {blocked && <p className="studio-inspector-message">{blocked}</p>}
        {showing ? (
          <>
            {historical && <p>以下结果来自之前的配置或输入。</p>}
            {progress && (
              <div
                className="studio-progress-summary"
                data-phase={progress.phase}
              >
                <strong>
                  <StatusMark phase={progress.phase} />
                  {progress.label}
                </strong>
                {progress.total !== undefined && (
                  <span>
                    {progress.completed} / {progress.total} 条 Episode
                  </span>
                )}
                {!!progress.reused && <span>复用 {progress.reused} 条</span>}
                {progress.stepCount !== undefined &&
                  progress.stepCount !== (progress.total ?? 0) && (
                    <span>
                      {progress.stepsDone} / {progress.stepCount} 步
                    </span>
                  )}
              </div>
            )}
            <NodeResults run={run} nodeID={id} />
          </>
        ) : (
          children
        )}
      </div>
      {work && (
        <div className="studio-inspector-actions">
          <button
            className="studio-primary-action"
            type="button"
            disabled={busy || !!blocked}
            onClick={() => onRun("node")}
          >
            <Play size={14} aria-hidden />
            运行此节点
          </button>
          <button
            type="button"
            disabled={busy || !!blocked}
            onClick={() => onRun("through")}
          >
            <Route size={14} aria-hidden />
            运行至此
          </button>
        </div>
      )}
    </aside>
  );
}
