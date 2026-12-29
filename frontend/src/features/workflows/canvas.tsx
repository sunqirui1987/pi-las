/** React Flow 负责视口和拖线，业务图和编辑历史由工作流页面管理。 */
import {
  Background,
  Handle,
  MarkerType,
  MiniMap,
  NodeToolbar,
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
  FolderOpen,
  Hand,
  Link2,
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
import { useEffect, useRef, useState, type ReactNode } from "react";
import type {
  FlowEdge,
  Graph,
  WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { CanvasButton, CanvasPalette } from "./canvas-chrome";
import { CanvasPorts } from "./canvas-ports";

/** 画布展示的数据与服务端业务图分开，位置始终由业务图保存。 */
type CardNode = Node<
  { label: string; note: string; kind: "input" | "output" | "work" },
  "studioCard"
>;

/** 一入一出端点与后端固定编号相同，不重复创建或删除。 */
const endpoints: CardNode[] = [
  {
    id: "input",
    type: "studioCard",
    position: { x: 0, y: 0 },
    data: { kind: "input", label: "输入数据集", note: "点击选择数据集" },
    draggable: false,
    deletable: false,
  },
  {
    id: "output",
    type: "studioCard",
    position: { x: 620, y: 0 },
    data: { kind: "output", label: "输出数据集", note: "点击查看运行结果" },
    draggable: false,
    deletable: false,
  },
];

/** 卡片使用左右数据端口，点击即可查看版本与映射。 */
function StudioCard({ data, isConnectable }: NodeProps<CardNode>) {
  const Icon =
    data.kind === "input" ? LogIn : data.kind === "output" ? LogOut : Puzzle;
  return (
    <div className="studio-node-card" data-kind={data.kind}>
      {data.kind !== "input" && (
        <Handle
          type="target"
          position={Position.Left}
          isConnectable={isConnectable}
        />
      )}
      <span className="studio-node-mark">
        <Icon size={17} aria-hidden />
      </span>
      <span className="studio-node-copy">
        <strong>{data.label}</strong>
        <small>{data.note}</small>
      </span>
      {data.kind !== "output" && (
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

/** 固定卡片尺寸供端口、边界和缩略图在受控节点更新后继续使用。 */
const cardSize = { width: 204, height: 62 };

/** 画布组件只接收业务状态、用户动作和可选的属性浮层。 */
type CanvasProps = {
  graph: Graph;
  library: WorkNodeSummary[];
  selected: string;
  editable: boolean;
  libraryError?: string;
  canUndo: boolean;
  canRedo: boolean;
  inputNote?: string;
  outputNote?: string;
  nodeNotes?: Record<string, string>;
  reveal?: { id: string };
  children?: ReactNode;
  /** 应用新的编排图。 */
  onChange: (graph: Graph) => void;
  /** 切换当前选中的卡片。 */
  onSelect: (id: string) => void;
  /** 在视口位置插入指定工作节点。 */
  onInsert: (node: WorkNodeSummary, position: XYPosition) => void;
  /** 重新获取节点库。 */
  onRetryLibrary: () => void;
  /** 在当前画布上打开节点库弹窗。 */
  onOpenLibrary: () => void;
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
function canvasNodes(graph: Graph, library: WorkNodeSummary[]): CardNode[] {
  return [
    ...endpoints,
    ...graph.nodes.map((node): CardNode => {
      const item = library.find(
        (entry) =>
          entry.node_id === node.ref.node_id &&
          entry.version === node.ref.version,
      );
      const name =
        item?.name ??
        library.find((entry) => entry.node_id === node.ref.node_id)?.name;
      return {
        id: node.id,
        type: "studioCard",
        position: { x: node.x, y: node.y },
        data: {
          kind: "work",
          label: node.name || name || "工作节点",
          note:
            "v" +
            node.ref.version +
            (item
              ? item.ready
                ? " · " + item.step_count + " 个算子"
                : " · 暂不可运行"
              : ""),
        },
      };
    }),
  ];
}

/** 运行时只支持一条链，拖线和键盘共用规则。 */
function connectionError(graph: Graph, edge: FlowEdge) {
  if (edge.from === "output" || edge.to === "input")
    return "请选择输出端口与输入端口。";
  if (
    graph.edges.some((link) => link.from === edge.from || link.to === edge.to)
  )
    return "这个端口已有连线，请先断开。";
  let hops = 0;
  for (
    let next = edge.to;
    next;
    next = graph.edges.find((link) => link.from === next)?.to ?? ""
  ) {
    if (next === edge.from || hops > graph.edges.length)
      return "工作流不能形成循环。";
    hops += 1;
  }
  return "";
}

/** 浮层关闭后归还焦点，点击画布则回到编排。 */
function CanvasSurface({
  graph,
  library,
  selected,
  editable,
  libraryError,
  canUndo,
  canRedo,
  inputNote,
  outputNote,
  nodeNotes,
  reveal,
  children,
  onChange,
  onSelect,
  onInsert,
  onRetryLibrary,
  onOpenLibrary,
  onUndo,
  onRedo,
}: CanvasProps) {
  const canvas = useReactFlow<CardNode>();
  const scale = useStore((state) => state.transform[2]);
  const root = useRef<HTMLDivElement>(null);
  const [overlay, setOverlay] = useState<"add" | "connect">();
  const [anchor, setAnchor] = useState<XYPosition>();
  const [pan, setPan] = useState(true);
  const [map, setMap] = useState(true);
  const [error, setError] = useState("");
  const [markedNodes, setMarkedNodes] = useState<string[]>([]);
  const [markedEdges, setMarkedEdges] = useState<string[]>([]);
  const [moving, setMoving] = useState<Record<string, XYPosition>>({});
  const nodes = canvasNodes(graph, library).map((node) => ({
    ...node,
    ...cardSize,
    data: {
      ...node.data,
      note:
        (node.id === "input"
          ? inputNote
          : node.id === "output"
            ? outputNote
            : nodeNotes?.[node.id] || undefined) ?? node.data.note,
    },
    ariaLabel: node.data.label,
    selected: selected === node.id || markedNodes.includes(node.id),
    position: moving[node.id] ?? node.position,
  }));
  const edges = graph.edges.map((edge) => ({
    id: edge.from + ":" + edge.to,
    source: edge.from,
    target: edge.to,
    selected: markedEdges.includes(edge.from + ":" + edge.to),
    markerEnd: { type: MarkerType.ArrowClosed, color: "#aeb7c8" },
  }));

  useEffect(() => {
    if (!overlay || !editable) return;
    const control =
      overlay === "add"
        ? ".studio-palette button[aria-expanded]"
        : ".studio-connections select";
    root.current?.querySelector<HTMLElement>(control)?.focus();
  }, [overlay, editable]);

  useEffect(() => {
    if (!reveal) return;
    void canvas.fitView({ nodes: [reveal], duration: 220, maxZoom: 1.1 });
  }, [canvas, reveal]);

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

  /** 用当前窗口中央或右键位置插入，避开重叠的卡片。 */
  function insert(node: WorkNodeSummary) {
    const bounds = root.current?.getBoundingClientRect();
    if (!bounds) return;
    const point =
      anchor ??
      canvas.screenToFlowPosition({
        x: bounds.left + bounds.width / 2,
        y: bounds.top + bounds.height / 2,
      });
    let y = point.y - 32;
    const x = Math.max(-9900, Math.min(9900, point.x - 100));
    while (
      nodes.some(
        (item) =>
          Math.abs(item.position.x - x) < 216 &&
          Math.abs(item.position.y - y) < 78,
      )
    ) {
      y += 92;
    }
    onInsert(node, {
      x: Math.round(x),
      y: Math.round(Math.max(-9900, Math.min(9900, y))),
    });
    closeTools();
  }

  /** 数据集端点已有固定实例，菜单导航至对应卡片。 */
  function focusEndpoint(id: "input" | "output") {
    void canvas.fitView({ nodes: [{ id }], duration: 220, maxZoom: 1.1 });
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
    if (!problem) onChange({ ...graph, edges: [...graph.edges, edge] });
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
        toggle(undefined);
        onSelect(id);
      }}
    >
      <ReactFlow<CardNode>
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        onConnect={handleConnect}
        onNodesChange={handleNodes}
        onNodeClick={(_, node) => {
          toggle(undefined);
          onSelect(node.id);
        }}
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
        fitViewOptions={{ padding: 0.28, maxZoom: 1.05 }}
        proOptions={{ hideAttribution: true }}
      >
        <Background gap={6} size={0.55} color="#292929" />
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
          >
            <FolderOpen size={20} />
          </Link>
          <CanvasButton
            label="定位数据集端点"
            onClick={() => {
              void canvas.fitView({
                nodes: endpoints,
                padding: 0.25,
                maxZoom: 1.1,
                duration: 220,
              });
            }}
          >
            <Database size={19} />
          </CanvasButton>
          <CanvasButton label="工作节点库" onClick={onOpenLibrary}>
            <Puzzle size={20} />
          </CanvasButton>
        </Panel>
        <Panel position="bottom-center" className="studio-dock-panel">
          {editable && overlay === "add" && (
            <CanvasPalette
              library={library}
              error={libraryError}
              retry={onRetryLibrary}
              limit={graph.nodes.length >= 12}
              onInsert={insert}
              onEndpoint={focusEndpoint}
              onClose={closeTools}
              onOpenLibrary={onOpenLibrary}
            />
          )}
          {editable && overlay === "connect" && (
            <CanvasPorts
              ports={nodes.map((node) => ({
                id: node.id,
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
        {children && <CardSettings nodeID={selected}>{children}</CardSettings>}
      </ReactFlow>
    </div>
  );
}

/** 设置面板跟随单张卡片，缩放时保持可操作的字号和宽度。 */
function CardSettings({
  nodeID,
  children,
}: {
  nodeID: string;
  children: ReactNode;
}) {
  const width = useStore((state) => state.width);
  const height = useStore((state) => state.height);
  const zoom = useStore((state) => state.transform[2]);
  const centerX = useStore((state) => {
    const node = state.nodeLookup.get(nodeID);
    return (
      ((node?.internals.positionAbsolute.x ?? 0) + cardSize.width / 2) *
        state.transform[2] +
      state.transform[0]
    );
  });
  const centerY = useStore((state) => {
    const node = state.nodeLookup.get(nodeID);
    return (
      ((node?.internals.positionAbsolute.y ?? 0) + cardSize.height / 2) *
        state.transform[2] +
      state.transform[1]
    );
  });
  const halfWidth = Math.min(300, width - 20) / 2;
  const boundedX = Math.max(
    halfWidth + 10,
    Math.min(width - halfWidth - 10, centerX),
  );
  const above =
    height - centerY - (cardSize.height * zoom) / 2 < 235 &&
    centerY > height / 2;
  return (
    <NodeToolbar
      nodeId={nodeID}
      position={above ? Position.Top : Position.Bottom}
      isVisible
      className="studio-node-settings nodrag nopan nowheel"
      style={{ marginLeft: boundedX - centerX }}
    >
      {children}
    </NodeToolbar>
  );
}
