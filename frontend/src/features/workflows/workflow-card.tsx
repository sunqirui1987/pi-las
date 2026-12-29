/** 目录卡片只展示共享布局和本人运行摘要，画布与历史各有独立入口。 */
import { Ellipsis, Eye, History, Pencil, Trash2 } from "lucide-react";
import Link from "next/link";
import { useId, useRef } from "react";
import type {
  GraphPreview,
  WorkflowListItem,
} from "../../adapters/workflows/workflows";
import { previewLayout } from "./canvas-layout";
import { RunStatusLabel, RunTime } from "./run-fields";
import { runStatusText } from "./run-status";

/** 缩略图复用画布尺寸，连线从右端口到左端口，未连接的卡片保持分离。 */
function WorkflowPreview({ preview }: { preview: GraphPreview }) {
  const { cards, edges, width, height } = previewLayout(preview);
  const positions = new Map(cards.map((card) => [card.id, card]));
  return (
    <svg viewBox="0 0 240 148" aria-hidden className="workflow-preview">
      {edges.map(({ from, to }) => {
        const source = positions.get(from);
        const target = positions.get(to);
        if (!source || !target) {
          return null;
        }
        const x = source.x + width;
        const y = source.y + height / 2;
        const endY = target.y + height / 2;
        const bend = Math.max(width / 4, (target.x - x) / 2);
        return (
          <path
            key={from}
            d={`M ${x} ${y} C ${x + bend} ${y} ${target.x - bend} ${endY} ${target.x} ${endY}`}
          />
        );
      })}
      {cards.map(({ id, x, y }) => (
        <g key={id} transform={`translate(${x},${y})`}>
          <rect width={width} height={height} rx={height * 0.23} />
          <circle cx={width * 0.2} cy={height / 2} r={height * 0.14} />
          <rect
            x={width * 0.37}
            y={height * 0.44}
            width={width * 0.45}
            height={height * 0.12}
            rx={1}
          />
        </g>
      ))}
    </svg>
  );
}

/** 点击卡片打开画布，右下角状态直达运行结果，删除始终经过权限判断与二次确认。 */
export function WorkflowCard({
  item,
  onDelete,
  onHistory,
}: {
  item: WorkflowListItem;
  /** 就地查看本人发起的运行。 */
  onHistory: (id: string) => void;
  /** 交由目录打开所选工作流的删除确认。 */
  onDelete: (item: WorkflowListItem) => void;
}) {
  const menuID = useId();
  const menu = useRef<HTMLDivElement>(null);
  const canvas = "/workflows/" + item.workflow_id;
  const EditIcon = item.editable ? Pencil : Eye;
  const status = item.last_run_status
    ? runStatusText[item.last_run_status]
    : "未运行";
  const action = item.editable ? "编辑画布" : "查看画布";

  /** 先收起浮层并归还焦点，再打开确认弹窗或切换标签页。 */
  function closeMenu() {
    menu.current?.hidePopover();
  }

  return (
    <div className="workflow-card">
      <Link
        className="workflow-open"
        href={canvas}
        target="_blank"
        rel="noopener"
        title={item.name + " · 在新标签页打开"}
      >
        <span className="workflow-cover">
          {item.preview && <WorkflowPreview preview={item.preview} />}
        </span>
        <span className="workflow-caption">
          <strong>{item.name}</strong>
          <span>
            {item.last_run_at && (
              <>
                <RunTime value={item.last_run_at} compact /> ·{" "}
              </>
            )}
            {item.preview && (item.preview.nodes?.length ?? 0) + 2 + " 个节点"}
          </span>
        </span>
      </Link>
      <button
        type="button"
        className="workflow-result-link"
        aria-haspopup="dialog"
        onClick={() => onHistory(item.workflow_id)}
        title="查看运行结果"
        aria-label={item.name + " 的运行结果，" + status}
      >
        <RunStatusLabel status={item.last_run_status} />
      </button>
      <button
        className="workflow-more"
        type="button"
        aria-label={item.name + " 的更多操作"}
        popoverTarget={menuID}
      >
        <Ellipsis size={18} aria-hidden />
      </button>
      <div className="workflow-menu" id={menuID} ref={menu} popover="auto">
        <Link href={canvas} target="_blank" rel="noopener" onClick={closeMenu}>
          <EditIcon size={15} aria-hidden />
          {action}
        </Link>
        <button
          type="button"
          aria-haspopup="dialog"
          onClick={() => {
            closeMenu();
            onHistory(item.workflow_id);
          }}
        >
          <History size={15} aria-hidden />
          运行结果
        </button>
        {item.deletable && (
          <button
            type="button"
            className="danger"
            onClick={() => {
              closeMenu();
              onDelete(item);
            }}
          >
            <Trash2 size={15} aria-hidden />
            删除工作流
          </button>
        )}
      </div>
    </div>
  );
}
