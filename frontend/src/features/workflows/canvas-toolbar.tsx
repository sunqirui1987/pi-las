/** 画布底部的操作栏，只处理当前视口和界面意图。 */
import { useRef, type ReactNode } from "react";
import {
  ArrowDownWideNarrow,
  ArrowRight,
  Grid2X2,
  Hand,
  Maximize,
  Minus,
  Plus,
  Redo2,
  Undo2,
} from "lucide-react";
import { Panel, useReactFlow, useViewport } from "@xyflow/react";

/** 复用画布实例的视口操作，不写入草稿。 */
export function CanvasToolbar({
  onAdd,
  palette,
  onClosePalette,
  onLayout,
  grid,
  onGrid,
  pan,
  onPan,
  onUndo,
  onRedo,
  canUndo,
  canRedo,
  editable,
}: {
  onAdd: () => void;
  palette?: (close: () => void) => ReactNode;
  onClosePalette: () => void;
  onLayout: (direction: "horizontal" | "vertical") => void;
  grid: boolean;
  onGrid: () => void;
  pan: boolean;
  onPan: () => void;
  onUndo: () => void;
  onRedo: () => void;
  canUndo: boolean;
  canRedo: boolean;
  editable: boolean;
}) {
  const { zoomOut, zoomIn, fitView, zoomTo } = useReactFlow();
  const { zoom } = useViewport();
  const addButton = useRef<HTMLButtonElement>(null);

  /** 主动关闭或选择算子后将焦点交还给入口；点到别处时保留新焦点。 */
  function closePalette() {
    onClosePalette();
    addButton.current?.focus();
  }

  return (
    <Panel position="bottom-center" className="canvas-dock">
      {palette && (
        <div
          className="canvas-palette-anchor"
          onBlur={(event) => {
            if (
              event.relatedTarget &&
              !event.currentTarget.contains(event.relatedTarget)
            ) {
              if (event.relatedTarget !== addButton.current) onClosePalette();
            }
          }}
          onKeyDown={(event) => {
            if (event.key !== "Escape") return;
            event.stopPropagation();
            closePalette();
          }}
        >
          {palette(closePalette)}
        </div>
      )}
      <nav aria-label="画布工具" className="canvas-dock-actions">
        <button
          type="button"
          className="canvas-icon"
          aria-label="添加节点"
          title="添加节点"
          aria-haspopup="dialog"
          aria-expanded={!!palette}
          ref={addButton}
          onClick={onAdd}
          disabled={!editable}
        >
          <Plus size={18} aria-hidden />
        </button>
        <button
          type="button"
          className="canvas-icon"
          aria-label="撤销"
          title="撤销"
          disabled={!canUndo}
          onClick={onUndo}
        >
          <Undo2 size={17} aria-hidden />
        </button>
        <button
          type="button"
          className="canvas-icon"
          aria-label="重做"
          title="重做"
          disabled={!canRedo}
          onClick={onRedo}
        >
          <Redo2 size={17} aria-hidden />
        </button>
        <span className="canvas-dock-divider" />
        <button
          type="button"
          className="canvas-icon"
          aria-label="缩小"
          onClick={() => void zoomOut()}
        >
          <Minus size={17} aria-hidden />
        </button>
        <button
          type="button"
          className="canvas-icon canvas-zoom"
          aria-label="缩放复位"
          title="缩放复位"
          onClick={() => void zoomTo(1)}
        >
          {Math.round(zoom * 100)}%
        </button>
        <button
          type="button"
          className="canvas-icon"
          aria-label="放大"
          onClick={() => void zoomIn()}
        >
          <Plus size={17} aria-hidden />
        </button>
        <button
          type="button"
          className="canvas-icon"
          aria-label="适应视图"
          title="适应视图"
          onClick={() => void fitView({ maxZoom: 1 })}
        >
          <Maximize size={16} aria-hidden />
        </button>
        <details className="canvas-view-tools">
          <summary
            className="canvas-icon"
            aria-label="视图工具"
            title="视图工具"
          >
            <Grid2X2 size={16} aria-hidden />
          </summary>
          <div className="canvas-view-menu">
            <button type="button" onClick={() => onLayout("horizontal")}>
              <ArrowRight size={15} aria-hidden />
              横向布局
            </button>
            <button type="button" onClick={() => onLayout("vertical")}>
              <ArrowDownWideNarrow size={15} aria-hidden />
              纵向布局
            </button>
            <button type="button" aria-pressed={grid} onClick={onGrid}>
              <Grid2X2 size={15} aria-hidden />
              显示网格
            </button>
          </div>
        </details>
        <button
          type="button"
          className="canvas-icon"
          aria-label="手形工具"
          title="手形工具"
          aria-pressed={pan}
          onClick={onPan}
        >
          <Hand size={16} aria-hidden />
        </button>
      </nav>
    </Panel>
  );
}
