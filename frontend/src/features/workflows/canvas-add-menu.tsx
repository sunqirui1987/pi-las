/** 在鼠标或拖线松手位置显示算子库，选中前不写草稿。 */
import { useLayoutEffect, useRef } from "react";
import type { XYPosition } from "@xyflow/react";
import type { Operator } from "../../adapters/operators/catalog";
import { NodePalette, type PaletteOption } from "./node-palette";
import type { NodeCatalog } from "./use-canvas-catalog";

/** 锚点使用画布像素，菜单在窄屏和窗口缩放时保持完整可见。 */
export function CanvasAddMenu({
  point,
  catalog,
  candidates,
  onAdd,
  onClose,
}: {
  point: XYPosition;
  catalog: NodeCatalog;
  candidates?: PaletteOption[];
  onAdd: (operator: Operator, input?: string) => void;
  onClose: (restoreFocus: boolean) => void;
}) {
  const menu = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const element = menu.current;
    const stage = element?.parentElement;
    if (!element || !stage) return;

    /** 菜单筛选改变高度时也重新限制位置。 */
    function update() {
      if (!element || !stage) return;
      const gap = 8;
      element.style.left =
        Math.max(
          gap,
          Math.min(point.x, stage.clientWidth - element.offsetWidth - gap),
        ) + "px";
      element.style.top =
        Math.max(
          gap,
          Math.min(point.y, stage.clientHeight - element.offsetHeight - gap),
        ) + "px";
    }

    update();
    const observer = new ResizeObserver(update);
    observer.observe(stage);
    observer.observe(element);
    return () => observer.disconnect();
  }, [point]);

  useLayoutEffect(() => {
    /** 从端口拖线产生的松手不算外部点击；仅在下一次按下时关闭。 */
    function closeFromOutside(event: PointerEvent) {
      if (
        event.target instanceof Node &&
        !menu.current?.contains(event.target)
      ) {
        onClose(false);
      }
    }

    document.addEventListener("pointerdown", closeFromOutside);
    return () => document.removeEventListener("pointerdown", closeFromOutside);
  }, [onClose]);

  return (
    <div
      ref={menu}
      className="canvas-add-menu"
      onBlur={(event) => {
        if (
          event.relatedTarget &&
          !event.currentTarget.contains(event.relatedTarget)
        ) {
          onClose(false);
        }
      }}
      onKeyDown={(event) => {
        if (event.key !== "Escape") return;
        event.stopPropagation();
        onClose(true);
      }}
    >
      <NodePalette
        catalog={catalog}
        candidates={candidates}
        editable
        onAdd={onAdd}
        onClose={() => onClose(true)}
      />
    </div>
  );
}
