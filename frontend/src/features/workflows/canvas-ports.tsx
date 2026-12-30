/** 在浮层中提供不用拖线的键盘操作。 */
import { Link2, X } from "lucide-react";
import { useState } from "react";
import type { FlowEdge } from "../../adapters/workflows/workflows";
import { CanvasButton } from "./canvas-chrome";

/** 端口选择只需要画布节点的地址与显示名称。 */
type Port = { id: string; label: string; input: boolean };

/** 可访问地连接和断开端口，校验由画布共用规则处理。 */
export function CanvasPorts({
  ports,
  edges,
  onConnect,
  onDisconnect,
  onClose,
}: {
  ports: Port[];
  edges: FlowEdge[];
  /** 提交连接意图。 */
  onConnect: (edge: FlowEdge) => void;
  /** 移除一条选中的连线。 */
  onDisconnect: (edge: FlowEdge) => void;
  /** 关闭面板。 */
  onClose: () => void;
}) {
  const [source, setSource] = useState("input");
  const [target, setTarget] = useState("output");

  const to = ports.some((node) => node.id === target) ? target : "output";
  const sources = ports.filter((port) =>
    to === "preview"
      ? port.input || port.id === "output"
      : port.id !== "preview" && port.id !== "output",
  );
  const from = sources.some((node) => node.id === source) ? source : "input";
  return (
    <section
      className="studio-popover studio-connections"
      aria-label="端口连线"
      onKeyDown={(event) => {
        if (event.key === "Escape") onClose();
      }}
    >
      <div className="studio-menu-title">
        <span>端口连线</span>
        <CanvasButton label="关闭端口面板" onClick={onClose}>
          <X size={16} />
        </CanvasButton>
      </div>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          onConnect({ from, to });
        }}
      >
        <label>
          从
          <select
            value={from}
            onChange={(event) => setSource(event.target.value)}
          >
            {sources.map((port) => (
              <option key={port.id} value={port.id}>
                {port.label}
              </option>
            ))}
          </select>
        </label>
        <label>
          到
          <select
            value={to}
            onChange={(event) => setTarget(event.target.value)}
          >
            {ports
              .filter((port) => !port.input)
              .map((port) => (
                <option key={port.id} value={port.id}>
                  {port.label}
                </option>
              ))}
          </select>
        </label>
        <button type="submit">
          <Link2 size={15} />
          连接
        </button>
      </form>
      {!!edges.length && (
        <ul aria-label="已连接端口">
          {edges.map((edge) => (
            <li key={edge.from + ":" + edge.to}>
              <span>
                {ports.find((port) => port.id === edge.from)?.label} →{" "}
                {ports.find((port) => port.id === edge.to)?.label}
              </span>
              <button type="button" onClick={() => onDisconnect(edge)}>
                断开
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
