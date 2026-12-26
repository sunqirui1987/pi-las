/** 将节点属性卡定位到端口画布内，不改变节点或业务草稿。 */
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useStore } from "@xyflow/react";

/** 优先显示在节点下方，空间不足时翻到上方或夹在工作区内。 */
export function CanvasNodeEditor({
  nodeId,
  children,
}: {
  nodeId: string;
  children: ReactNode;
}) {
  const node = useStore((state) => state.nodeLookup.get(nodeId));
  const [x, y, zoom] = useStore((state) => state.transform);
  const width = useStore((state) => state.width);
  const height = useStore((state) => state.height);
  const card = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  useLayoutEffect(() => {
    const element = card.current;
    if (!element) return;
    const observer = new ResizeObserver(([entry]) => {
      if (!entry) return;
      setSize({
        width: entry.contentRect.width,
        height: entry.contentRect.height,
      });
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  if (!node) return null;
  const point = node.internals.positionAbsolute;
  const left = point.x * zoom + x;
  const top = point.y * zoom + y;
  const center = left + ((node.measured.width ?? 0) * zoom) / 2;
  const gap = 8;
  const below = top + (node.measured.height ?? 0) * zoom + gap;
  const above = top - size.height - gap;
  // 为底栏留出空间；视口变化只更新浮层位置。
  const maxTop = height - size.height - 110;
  const targetTop = below <= maxTop || above < gap ? below : above;
  return (
    <div
      ref={card}
      className="node-editor-anchor nodrag nopan nowheel"
      style={{
        left: Math.max(
          gap,
          Math.min(center - size.width / 2, width - size.width - gap),
        ),
        top: Math.max(gap, Math.min(targetTop, maxTop)),
        width: "min(25rem, calc(100% - 1rem))",
      }}
    >
      {children}
    </div>
  );
}
