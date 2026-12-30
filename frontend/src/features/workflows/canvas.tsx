/** React Flow 负责视口和拖线，业务图和编辑历史由工作流页面管理。 */
import {
  Background,
  Handle,
  MarkerType,
  MiniMap,
  Panel,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  useStore,
  type Connection,
  type Node,
  type NodeChange,
  type NodeProps,
  type XYPosition,
} from "@xyflow/react";
import {
  Database,
  Merge,
  ListPlus,
  Eye,
  FolderOpen,
  Hand,
  Link2,
  LayoutGrid,
  LogIn,
  LogOut,
  Map as MapIcon,
  Maximize,
  Minus,
  MousePointer2,
  Plus,
  Puzzle,
  Redo2,
  Undo2,
} from "lucide-react";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import type {
  FlowEdge,
  DataKind,
  Graph,
  WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { CanvasButton, CanvasPalette } from "./canvas-chrome";
import {
  occupiedInput,
  connectionError,
  insertData,
  nodeLabel,
  inputNodes,
} from "./flow-data";
import { CanvasPorts } from "./canvas-ports";
import { StatusMark } from "./run-progress";
import type { NodeProgress, RunProgress } from "./run-status";
import {
  spacing,
  arrangeGraph,
  cardSize,
  outputPosition,
} from "./canvas-layout";

/** 画布展示的数据与服务端业务图分开，位置始终由业务图保存。 */
type CardNode = Node<
  {
    label: string;
    note: string;
    progress?: NodeProgress;
    kind: "input" | "output" | "work" | "preview" | "join" | "append";
    previewEnabled?: boolean;
    blocked?: string;
  },
  "studioCard"
>;

/** 数据集端点不写入业务节点，输出随流程长度移动。 */
function endpoint(id: "input" | "output", position: XYPosition): CardNode {
  const input = id === "input";
  return {
    id,
    type: "studioCard",
    position,
    draggable: false,
    deletable: false,
    data: {
      kind: id,
      label: input ? "输入数据集" : "输出数据集",
      note: input ? "请选择数据集" : "发布共享结果数据集",
    },
  };
}

/** 卡片只展示节点信息与运行状态，操作集中在属性面板。 */
function StudioCard({ data, isConnectable }: NodeProps<CardNode>) {
  const Icon = {
    input: LogIn,
    output: LogOut,
    work: Puzzle,
    preview: Eye,
    join: Merge,
    append: ListPlus,
  }[data.kind];
  const status = data.progress;
  const phase = status?.phase ?? "idle";
  return (
    <div className="studio-node-card" data-kind={data.kind} data-phase={phase}>
      {data.kind !== "input" && (
        <Handle
          type="target"
          position={Position.Left}
          isConnectable={isConnectable}
        />
      )}
      <div className="studio-node-main">
        <span className="studio-node-mark">
          <Icon size={17} aria-hidden />
        </span>
        <span className="studio-node-copy">
          <strong title={data.label}>{data.label}</strong>
          <small title={data.note}>{data.note}</small>
        </span>
      </div>
      <div className="studio-node-status">
        <StatusMark phase={phase} />
        <strong title={status?.label}>{status?.label}</strong>
        {status?.episode !== undefined && <span>Episode {status.episode}</span>}
        {status?.total !== undefined ? (
          <span className="studio-count">
            {status.completed} / {status.total} 条
          </span>
        ) : (
          <span className="studio-count">{status?.detail}</span>
        )}
      </div>
      {!!status?.stepCount && (
        <progress
          aria-label="节点步骤进度"
          max={status.stepCount}
          value={status.stepsDone}
        />
      )}
      {data.kind !== "preview" &&
        (data.kind !== "output" || data.previewEnabled) && (
          <Handle
            type="source"
            position={Position.Right}
            isConnectable={isConnectable}
          />
        )}
    </div>
  );
}

/** React Flow 的节点组件保持稳定，避免移动时重挂载端口。 */
const nodeTypes = { studioCard: StudioCard };

/** 画布只接收业务图和运行投影，属性面板不参与平移与缩放。 */
type CanvasProps = {
  graph: Graph;
  nodeCatalog: WorkNodeSummary[];
  selected: string;
  selectedSummary?: WorkNodeSummary;
  editable: boolean;
  nodesError?: string;
  canUndo: boolean;
  canRedo: boolean;
  inputNote?: string;
  inputNotes: Record<string, string>;
  counts?: Record<string, number>;
  episodeCount?: number;
  progress?: RunProgress;
  queued: boolean;
  problemNodeID?: string;
  reveal?: { id: string };
  /** 应用新的编排图。 */
  onChange: (graph: Graph) => void;
  /** 切换当前选中的卡片。 */
  onSelect: (id: string) => void;
  /** 离开画布前保护未保存的编辑。 */
  onNavigate: (event: { preventDefault: () => void }) => void;
  /** 在视口位置插入指定工作节点。 */
  onInsert: (node: WorkNodeSummary, position: XYPosition) => void;
  /** 重新获取可选工作节点。 */
  onRetryNodes: () => void;
  /** 撤销最近的编辑。 */
  onUndo: () => void;
  /** 恢复最近的撤销。 */
  onRedo: () => void;
};

/** 将浮动工具与实际 React Flow 视口连接。 */
export function Canvas(props: CanvasProps) {
  return (
    <ReactFlowProvider>
      <CanvasSurface {...props} />
    </ReactFlowProvider>
  );
}

/** 工作节点使用固定版本，目录缺旧版时仍显示熟悉的名称。 */
function canvasNodes(
  graph: Graph,
  nodeCatalog: WorkNodeSummary[],
  selectedSummary?: WorkNodeSummary,
): CardNode[] {
  return [
    endpoint("input", { x: 0, y: 0 }),
    endpoint("output", outputPosition(graph)),
    ...(graph.preview ? [previewCard(graph)] : []),
    ...graph.nodes.map((node): CardNode => {
      if (node.kind) {
        const incoming = graph.edges.filter((e) => e.to === node.id).length;
        const note =
          node.kind === "input" ? "请选择数据集" : incoming + " 路输入";
        return {
          id: node.id,
          type: "studioCard",
          position: { x: node.x, y: node.y },
          data: { kind: node.kind, label: nodeLabel(graph, node.id), note },
        };
      }
      const item =
        (selectedSummary?.node_id === node.ref?.node_id &&
        selectedSummary?.version === node.ref?.version
          ? selectedSummary
          : undefined) ??
        nodeCatalog.find(
          (entry) =>
            entry.node_id === node.ref?.node_id &&
            entry.version === node.ref?.version,
        );
      const name =
        item?.name ??
        nodeCatalog.find((entry) => entry.node_id === node.ref?.node_id)?.name;
      return {
        id: node.id,
        type: "studioCard",
        position: { x: node.x, y: node.y },
        data: {
          kind: "work",
          label: node.name ? nodeLabel(graph, node.id) : name || "工作节点",
          note:
            "工作节点 · v" +
            node.ref?.version +
            (item ? " · " + item.step_count + " 个步骤" : ""),
          blocked:
            item && !item.ready ? item.blocked_by || "暂不可运行" : undefined,
        },
      };
    }),
  ];
}

/** 预览卡只接受数据集端点，点击后打开已有的录制浏览器。 */
function previewCard(graph: Graph): CardNode {
  const from = graph.edges.find((edge) => edge.to === "preview")?.from;
  const labels: Record<string, string> = {
    input: "输入数据集",
    output: "输出数据集",
  };
  return {
    id: "preview",
    type: "studioCard",
    position: graph.preview!,
    data: {
      kind: "preview",
      label: "数据集预览",
      note: labels[from ?? ""] ?? nodeLabel(graph, from ?? ""),
    },
  };
}

/** 浮层关闭后归还焦点，点击画布则回到编排。 */
function CanvasSurface({
  graph,
  nodeCatalog,
  selected,
  selectedSummary,
  editable,
  nodesError,
  canUndo,
  canRedo,
  inputNote,
  inputNotes,
  counts,
  episodeCount,
  progress,
  queued,
  problemNodeID,
  reveal,
  onChange,
  onSelect,
  onNavigate,
  onInsert,
  onRetryNodes,
  onUndo,
  onRedo,
}: CanvasProps) {
  const canvas = useReactFlow<CardNode>();
  const scale = useStore((state) => state.transform[2]);
  const root = useRef<HTMLDivElement>(null);
  const width = useStore((state) => state.width);
  const height = useStore((state) => state.height);
  const [arrangement, setArrangement] = useState(0);
  const [overlay, setOverlay] = useState<"add" | "connect">();
  const [anchor, setAnchor] = useState<XYPosition>();
  const [pan, setPan] = useState(true);
  const [map, setMap] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState<FlowEdge>();
  const [markedNodes, setMarkedNodes] = useState<string[]>([]);
  const [markedEdges, setMarkedEdges] = useState<string[]>([]);
  const [moving, setMoving] = useState<Record<string, XYPosition>>({});
  /** 未受理时展示配置状态，运行中的节点优先展示已提交的检查点。 */
  function cardStatus(node: CardNode): NodeProgress {
    if (node.id === problemNodeID)
      return { phase: "blocked", label: "请检查配置" };
    const state = progress?.cards.get(node.id);
    if (state) return state;
    if (node.data.blocked)
      return { phase: "blocked", label: node.data.blocked };
    if (node.data.kind === "join" || node.data.kind === "append") {
      const count = counts?.[node.id];
      const enough = graph.edges.filter((e) => e.to === node.id).length >= 2;
      if (!enough) return { phase: "idle", label: "等待连接" };
      if (count === undefined) return { phase: "idle", label: "等待预检" };
      return { phase: "done", label: "已就绪", detail: count + " 条 Episode" };
    }
    if (node.data.kind === "input" && node.id !== "input") {
      const count = counts?.[node.id];
      return inputNotes[node.id]
        ? {
            phase: "done",
            label: "已选择",
            detail: count === undefined ? undefined : count + " 条 Episode",
          }
        : { phase: "idle", label: "待选择" };
    }
    if (node.id === "input") {
      const detail =
        episodeCount === undefined ? undefined : episodeCount + " 条 Episode";
      return {
        phase: inputNote ? "done" : "idle",
        label: inputNote ? "已选择" : "待选择",
        detail,
      };
    }
    if (node.id === "output") return { phase: "idle", label: "未发布" };
    if (node.id === "preview") {
      return { phase: "idle", label: "点击查看" };
    }
    if (queued) return { phase: "waiting", label: "读取进度中" };
    return { phase: "idle", label: "等待运行" };
  }
  const nodes = canvasNodes(graph, nodeCatalog, selectedSummary).map((node) => {
    const status = cardStatus(node);
    const note = inputNotes[node.id] || node.data.note;
    const count =
      status.total === undefined
        ? status.detail
        : "完成 " + status.completed + " / " + status.total + " 条";
    return {
      ...node,
      ...cardSize,
      data: {
        ...node.data,
        note,
        progress: status,
        previewEnabled: !!graph.preview,
      },
      ariaLabel: [node.data.label, note, status.label, count]
        .filter(Boolean)
        .join("，"),
      selected: selected === node.id || markedNodes.includes(node.id),
      position: moving[node.id] ?? node.position,
    };
  });
  const edges = graph.edges.map((edge) => {
    const source = progress?.cards.get(edge.from)?.phase;
    const target = progress?.cards.get(edge.to)?.phase;
    const passed = source === "done" || source === "reused";
    const running = passed && target === "running";
    const finished = passed && (target === "done" || target === "reused");
    let color = "#747474";
    if (running) {
      color = "#8eb6ff";
    }
    if (finished) {
      color = "#55bda5";
    }
    return {
      id: edge.from + ":" + edge.to,
      source: edge.from,
      target: edge.to,
      selected: markedEdges.includes(edge.from + ":" + edge.to),
      animated: running,
      style: { "--xy-edge-stroke": color } as React.CSSProperties,
      markerEnd: { type: MarkerType.ArrowClosed, color },
    };
  });

  useEffect(() => {
    if (!overlay || !editable) return;
    const control =
      overlay === "add"
        ? ".studio-palette button[aria-expanded]"
        : ".studio-connections select";
    root.current?.querySelector<HTMLElement>(control)?.focus();
  }, [overlay, editable]);

  // 只在视口尺寸或选中目标变化时调整位置，轮询不会打断缩放和拖动。
  useEffect(() => {
    const viewport = root.current;
    if (!viewport || !width || !height) return;
    const frame = requestAnimationFrame(() => {
      const node = selected && canvas.getNode(selected);
      const bounds = canvas.getNodesBounds(canvas.getNodes());
      const readable =
        width > bounds.width * 0.78 && height > bounds.height + 140;
      if (node && !readable) {
        centerCard(canvas, node, viewport);
      } else {
        void canvas.fitView({ padding: 0.12, maxZoom: 1.08, duration: 180 });
      }
    });
    return () => cancelAnimationFrame(frame);
  }, [canvas, width, height, selected, reveal, arrangement]);

  /** 切换浮层时取消右键插入位置。 */
  function toggle(panel: typeof overlay) {
    setAnchor(undefined);
    setError("");
    setOverlay(overlay === panel ? undefined : panel);
  }

  /** 关闭工具并把键盘焦点交回打开它的按钮。 */
  function closeTools() {
    const label = overlay === "add" ? "添加节点" : "端口连线";
    toggle(undefined);
    root.current
      ?.querySelector<HTMLButtonElement>('button[aria-label="' + label + '"]')
      ?.focus();
  }

  /** 打开卡片时收起当前工具，视口按面板占用的空间调整。 */
  function inspect(id: string) {
    toggle(undefined);
    onSelect(id);
  }

  /** 用当前窗口中央或右键位置插入，避开重叠的卡片。 */
  function insert(
    node: WorkNodeSummary | "preview" | DataKind,
    link?: FlowEdge,
  ) {
    const bounds = root.current?.getBoundingClientRect();
    if (!bounds) return;
    const point =
      anchor ??
      canvas.screenToFlowPosition({
        x: bounds.left + bounds.width / 2,
        y: bounds.top + bounds.height / 2,
      });
    let y = point.y - cardSize.height / 2;
    const x = Math.max(-9900, Math.min(9900, point.x - cardSize.width / 2));
    while (
      nodes.some(
        (item) =>
          Math.abs(item.position.x - x) < cardSize.width + 12 &&
          Math.abs(item.position.y - y) < cardSize.height + 16,
      )
    ) {
      y += cardSize.height + 30;
    }
    const position = {
      x: Math.round(x),
      y: Math.round(Math.max(-9900, Math.min(9900, y))),
    };
    if (typeof node === "string" && node !== "preview") {
      if (graph.nodes.length >= 12 || !editable) {
        return;
      }
      const id = "node_" + crypto.randomUUID();
      const inserted = insertData(graph, node, id, position, link);
      // 快捷合并占用原来算子的位置，只将该列和后面的卡片右移，避免向左折返。
      const target = link && graph.nodes.find((n) => n.id === link.to);
      const right = Math.max(
        ...graph.nodes.map((n) => n.x),
        graph.preview?.x ?? 0,
      );
      if (target && right + spacing <= 9900) {
        inserted.nodes = inserted.nodes.map((n) => {
          if (n.id === id) return { ...n, x: target.x, y: target.y };
          return n.x >= target.x ? { ...n, x: n.x + spacing } : n;
        });
        if (graph.preview && graph.preview.x >= target.x) {
          inserted.preview = { ...graph.preview, x: graph.preview.x + spacing };
        }
      }
      onChange(inserted);
      onSelect(id);
      setPending(undefined);
    } else if (node === "preview") {
      const from =
        selected === "output" || inputNodes(graph).includes(selected)
          ? selected
          : "input";
      onChange({
        ...graph,
        preview: position,
        edges: [...graph.edges, { from, to: "preview" }],
      });
      onSelect("preview");
    } else {
      onInsert(node, position);
    }
    closeTools();
  }

  /** 追加输入和合并卡可重复创建，输出和预览卡只定位唯一实例。 */
  function focusEndpoint(
    id: "input" | "output" | "preview" | "join" | "append",
  ) {
    if (id === "join" || id === "append" || id === "input") {
      insert(id);
      return;
    }
    if (id === "preview" && !graph.preview) {
      insert("preview");
      return;
    }
    const viewport = root.current;
    const node = canvas.getNode(id);
    if (viewport && node) centerCard(canvas, node, viewport);
    closeTools();
    onSelect(id);
  }

  /** 只接受现有节点的合法连线。 */
  function connect(edge: FlowEdge) {
    if (
      !editable ||
      !nodes.some((node) => node.id === edge.from) ||
      !nodes.some((node) => node.id === edge.to)
    )
      return;
    const problem = connectionError(graph, edge);
    setError(problem);
    setPending(problem === occupiedInput ? edge : undefined);
    if (!problem) {
      const edges =
        edge.to === "preview"
          ? graph.edges.filter((item) => item.to !== "preview")
          : graph.edges;
      onChange({ ...graph, edges: [...edges, edge] });
    }
  }

  /** 适配 React Flow 端口拖线。 */
  function handleConnect(link: Connection) {
    connect({ from: link.source, to: link.target });
  }

  /** 拖拽中的位置仅用于预览，松手后只写入一条撤销记录。 */
  function handleNodes(changes: NodeChange<CardNode>[]) {
    if (!editable) return;
    const moves = changes.filter(
      (change) => change.type === "position" && !!change.position,
    );
    const selection = changes.filter((change) => change.type === "select");
    if (selection.length) {
      setMarkedNodes((previous) => {
        const next = new Set(previous);
        for (const change of selection) {
          if (change.selected) next.add(change.id);
          else next.delete(change.id);
        }
        return [...next];
      });
    }
    if (moves.length) {
      setMoving((previous) => {
        const next = { ...previous };
        for (const change of moves) {
          if (change.type !== "position" || !change.position) continue;
          if (change.dragging) next[change.id] = change.position;
          else delete next[change.id];
        }
        return next;
      });
    }
    const positions = new Map(
      moves.flatMap((change) =>
        change.type === "position" && !change.dragging && change.position
          ? [[change.id, change.position] as const]
          : [],
      ),
    );
    if (!positions.size) return;
    onChange({
      ...graph,
      preview: positions.get("preview") ?? graph.preview,
      nodes: graph.nodes.map((node) => {
        const position = positions.get(node.id);
        return position ? { ...node, x: position.x, y: position.y } : node;
      }),
    });
  }

  return (
    <div
      className="studio-canvas"
      ref={root}
      aria-label="工作流画布"
      onKeyDown={(event) => {
        // React Flow 让卡片可聚焦；仅卡片自身的键盘操作打开配置。
        if (event.key !== "Enter" && event.key !== " ") return;
        if (
          !(event.target instanceof HTMLElement) ||
          !event.target.matches(".react-flow__node")
        )
          return;
        const id = event.target.dataset.id;
        if (!id) return;
        event.preventDefault();
        inspect(id);
      }}
    >
      <ReactFlow<CardNode>
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        onConnect={handleConnect}
        onNodesChange={handleNodes}
        onNodeClick={(_, node) => inspect(node.id)}
        onPaneClick={() => {
          setMarkedNodes([]);
          setMarkedEdges([]);
          toggle(undefined);
          onSelect("");
        }}
        onPaneContextMenu={(event) => {
          if (!editable) return;
          event.preventDefault();
          setAnchor(
            canvas.screenToFlowPosition({ x: event.clientX, y: event.clientY }),
          );
          setOverlay("add");
        }}
        onEdgesChange={(changes) => {
          const selection = changes.filter(
            (change) => change.type === "select",
          );
          if (!selection.length) return;
          setMarkedEdges((previous) => {
            const next = new Set(previous);
            for (const change of selection) {
              if (change.selected) next.add(change.id);
              else next.delete(change.id);
            }
            return [...next];
          });
        }}
        onDelete={({ nodes: removed, edges: deleted }) => {
          if (!editable) return;
          // 一次删除合并节点及其连线，避免两次变更覆盖或拆散撤销记录。
          const removedIDs = new Set(removed.map((node) => node.id));
          const deletedIDs = new Set(deleted.map((edge) => edge.id));
          if (removedIDs.has(selected)) onSelect("");
          setMarkedNodes((previous) =>
            previous.filter((id) => !removedIDs.has(id)),
          );
          setMarkedEdges((previous) =>
            previous.filter((id) => !deletedIDs.has(id)),
          );
          onChange({
            ...graph,
            preview: removedIDs.has("preview") ? undefined : graph.preview,
            nodes: graph.nodes.filter((node) => !removedIDs.has(node.id)),
            edges: graph.edges.filter(
              (edge) => !deletedIDs.has(edge.from + ":" + edge.to),
            ),
          });
        }}
        panOnDrag={pan ? true : [1, 2]}
        selectionOnDrag={!pan}
        nodesDraggable={editable}
        nodesConnectable={editable}
        nodeExtent={[
          [-9900, -9900],
          [10000, 10000],
        ]}
        deleteKeyCode={editable ? ["Backspace", "Delete"] : null}
        colorMode="dark"
        minZoom={0.18}
        maxZoom={2.4}
        fitView
        fitViewOptions={{ padding: 0.12, maxZoom: 1.08 }}
        proOptions={{ hideAttribution: true }}
      >
        <Background gap={16} size={0.85} color="#353535" />
        <Panel
          position="top-left"
          className="studio-rail"
          aria-label="工作台工具"
        >
          <Link
            className="studio-icon"
            href="/datasets"
            aria-label="数据集"
            title="数据集"
            onNavigate={onNavigate}
          >
            <FolderOpen size={20} />
          </Link>
          <CanvasButton
            label="定位数据集端点"
            onClick={() => {
              void canvas.fitView({
                nodes: nodes.slice(0, 2),
                padding: 0.25,
                maxZoom: 1.1,
                duration: 220,
              });
            }}
          >
            <Database size={19} />
          </CanvasButton>
        </Panel>
        <Panel position="bottom-center" className="studio-dock-panel">
          {editable && overlay === "add" && (
            <CanvasPalette
              availableNodes={nodeCatalog}
              error={nodesError}
              retry={onRetryNodes}
              limit={graph.nodes.length >= 12}
              onInsert={insert}
              onEndpoint={focusEndpoint}
              onClose={closeTools}
            />
          )}
          {editable && overlay === "connect" && (
            <CanvasPorts
              ports={nodes.map((node) => ({
                id: node.id,
                input: node.data.kind === "input",
                label: node.data.label,
              }))}
              edges={graph.edges}
              onConnect={connect}
              onClose={closeTools}
              onDisconnect={(edge) => {
                setError("");
                onChange({
                  ...graph,
                  edges: graph.edges.filter((item) => item !== edge),
                });
              }}
            />
          )}
          {error && (
            <p role="alert" className="studio-connect-error">
              {error}
              {pending &&
                editable &&
                graph.nodes.length < 12 &&
                connectionError(graph, pending) === error && (
                  <>
                    <button
                      type="button"
                      onClick={() => insert("join", pending)}
                    >
                      合并标注
                    </button>
                    <button
                      type="button"
                      onClick={() => insert("append", pending)}
                    >
                      追加数据集
                    </button>
                  </>
                )}
            </p>
          )}
          <div className="studio-dock" role="group" aria-label="画布工具栏">
            <CanvasButton
              label="添加节点"
              disabled={!editable}
              pressed={overlay === "add"}
              onClick={() => toggle("add")}
            >
              <Plus size={20} />
            </CanvasButton>
            <CanvasButton
              label="撤销"
              disabled={!editable || !canUndo}
              onClick={onUndo}
            >
              <Undo2 size={18} />
            </CanvasButton>
            <CanvasButton
              label="重做"
              disabled={!editable || !canRedo}
              onClick={onRedo}
            >
              <Redo2 size={18} />
            </CanvasButton>
            <span className="studio-divider" />
            <CanvasButton
              label="缩小"
              onClick={() => {
                void canvas.zoomOut({ duration: 160 });
              }}
            >
              <Minus size={17} />
            </CanvasButton>
            <button
              type="button"
              className="studio-icon studio-scale"
              title="恢复 100%"
              aria-label="恢复 100%"
              onClick={() => {
                void canvas.zoomTo(1, { duration: 180 });
              }}
            >
              {Math.round(scale * 100)}%
            </button>
            <CanvasButton
              label="放大"
              onClick={() => {
                void canvas.zoomIn({ duration: 160 });
              }}
            >
              <Plus size={17} />
            </CanvasButton>
            <CanvasButton
              label="整理布局"
              disabled={!editable || !graph.nodes.length}
              onClick={() => {
                const arranged = arrangeGraph(graph);
                if (
                  arranged.nodes.some(
                    (node, index) =>
                      node.x !== graph.nodes[index].x ||
                      node.y !== graph.nodes[index].y,
                  )
                ) {
                  onChange(arranged);
                }
                onSelect("");
                setArrangement((previous) => previous + 1);
              }}
            >
              <LayoutGrid size={16} />
            </CanvasButton>
            <CanvasButton
              label="适应画布"
              onClick={() => {
                void canvas.fitView({
                  padding: 0.25,
                  duration: 220,
                  maxZoom: 1.2,
                });
              }}
            >
              <Maximize size={16} />
            </CanvasButton>
            <span className="studio-divider" />
            <CanvasButton
              label="端口连线"
              disabled={!editable}
              pressed={overlay === "connect"}
              onClick={() => toggle("connect")}
            >
              <Link2 size={17} />
            </CanvasButton>
            <CanvasButton
              label="平移画布"
              pressed={pan}
              onClick={() => setPan(true)}
            >
              <Hand size={17} />
            </CanvasButton>
            <CanvasButton
              label="框选节点"
              pressed={!pan}
              onClick={() => setPan(false)}
            >
              <MousePointer2 size={17} />
            </CanvasButton>
            <CanvasButton
              label="切换缩略图"
              pressed={map}
              onClick={() => setMap(!map)}
            >
              <MapIcon size={17} />
            </CanvasButton>
          </div>
        </Panel>
        {map && (
          <MiniMap
            ariaLabel="工作流缩略图"
            position="bottom-right"
            className="studio-map"
            nodeColor="#444448"
            nodeBorderRadius={4}
            bgColor="#131313"
            maskColor="#0b0b0be0"
            maskStrokeColor="#414145"
            maskStrokeWidth={1}
            pannable
            zoomable
          />
        )}
      </ReactFlow>
    </div>
  );
}

/** 将卡片放在可操作区域；窄屏为底部属性面板留出空间。 */
function centerCard(
  canvas: ReturnType<typeof useReactFlow<CardNode>>,
  node: CardNode,
  viewport: HTMLElement,
) {
  const compact = viewport.clientWidth <= 760;
  const zoom = compact ? 1 : Math.max(0.8, Math.min(1.1, canvas.getZoom()));
  const x = (node.position.x + cardSize.width / 2) * zoom;
  const y = (node.position.y + cardSize.height / 2) * zoom;
  void canvas.setViewport(
    {
      x: viewport.clientWidth / 2 - x,
      y: viewport.clientHeight * 0.45 - y,
      zoom,
    },
    { duration: 220 },
  );
}
