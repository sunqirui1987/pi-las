/** 渲染完整画布图，并用单独的候选目录添加节点。 */
"use client";

import { useRef, useState, type ComponentProps, type ReactNode } from "react";
import {
  Background,
  type EdgeChange,
  ReactFlow,
  applyNodeChanges,
  type Connection,
  type OnConnectEnd,
  type NodeChange,
  type ReactFlowInstance,
  type XYPosition,
} from "@xyflow/react";
import type { Operator } from "../../adapters/operators/catalog";
import type { Graph } from "../../adapters/workflows/drafts";
import {
  allowedConnection,
  compatiblePorts,
  allowsEvidenceLink,
  definition,
  nodeOf,
} from "./graph-connections";
import { OperatorNode, type CanvasNode } from "./operator-node";

import { CanvasNodeEditor } from "./canvas-node-editor";
import { CanvasAddMenu } from "./canvas-add-menu";
import { CanvasToolbar } from "./canvas-toolbar";
import { arrangedPositions } from "./canvas-arrangement";
import { useCanvasLayout } from "./use-canvas-layout";
import type { NodeCatalog } from "./use-canvas-catalog";

/** 注册工作流节点，避免运行状态参与节点组件选择。 */
const nodeTypes = { operator: OperatorNode };

/** 锚点相对画布容器；连线来源只在从输出端口松手时存在。 */
type AddMenu = {
  point: XYPosition;
  position: XYPosition;
  source?: { node: string; port: string };
};

/** 将图展示为端口画布，节点坐标和选区不进入保存请求。 */
export function GraphCanvas({
  canvasId,
  graph,
  nodeCatalog,
  definitions: operators,
  selected,
  onSelect,
  onEdit,
  onCreated,
  editable,
  editorCard,
  toolbar,
}: {
  canvasId: string;
  graph: Graph;
  nodeCatalog: NodeCatalog;
  definitions: Operator[];
  selected: string;
  onSelect: (id: string) => void;
  onEdit: (graph: Graph) => void;
  onCreated: (id: string) => void;
  editable: boolean;
  editorCard: ReactNode;
  toolbar: Omit<
    ComponentProps<typeof CanvasToolbar>,
    "editable" | "onLayout" | "grid" | "onGrid" | "pan" | "onPan"
  >;
}) {
  const [grid, setGrid] = useState(true);
  const [pan, setPan] = useState(false);
  const [instance, setInstance] = useState<ReactFlowInstance<CanvasNode>>();
  const [menu, setMenu] = useState<AddMenu>();
  const stage = useRef<HTMLDivElement>(null);
  const { positions, setPositions, commitPositions, ready, retained } =
    useCanvasLayout(canvasId);
  const nodes: CanvasNode[] = graph.nodes.map((node, index) => {
    const entry = definition(graph, operators, node.id);
    return {
      id: node.id,
      type: "operator",
      position: (Object.hasOwn(positions, node.id)
        ? positions[node.id]
        : undefined) ?? {
        x: 95 + (index % 3) * 330,
        y: 90 + Math.floor(index / 3) * 245,
      },
      selected: selected === node.id,
      data: {
        title: entry?.name ?? node.operator_id,
        version: node.version,
        definition: entry,
      },
    };
  });
  const edges = graph.edges.map((edge) => ({
    id: edge.from + "→" + edge.to,
    source: nodeOf(edge.from),
    target: nodeOf(edge.to),
    sourceHandle: edge.from.split(".")[1],
    targetHandle: edge.to.split(".")[1],
    animated: false,
    interactionWidth: 22,
  }));

  /** 只消费布局事件，删除必须由明确的业务操作提交。 */
  function updatePositions(changes: NodeChange<CanvasNode>[]) {
    const movement = changes.filter((change) => change.type === "position");
    if (movement.length === 0) return;
    const next = applyNodeChanges(movement, nodes);
    setPositions(
      Object.fromEntries(next.map((node) => [node.id, node.position])),
    );
  }

  /** 删除明确选中的连线；节点删除仍在编辑卡确认。 */
  function updateEdges(changes: EdgeChange[]) {
    if (!editable) return;
    const removed = new Set(
      changes.flatMap((change) =>
        change.type === "remove" ? [change.id] : [],
      ),
    );
    if (!removed.size) return;
    onEdit({
      ...graph,
      edges: graph.edges.filter(
        (edge) => !removed.has(edge.from + "→" + edge.to),
      ),
    });
  }

  /** 保存本次拖动最终坐标，不改变草稿修订。 */
  function stopDrag(
    _event: unknown,
    movedNode: CanvasNode,
    moved: CanvasNode[],
  ) {
    const coordinates = new Map(moved.map((node) => [node.id, node.position]));
    coordinates.set(movedNode.id, movedNode.position);
    commitPositions(
      Object.fromEntries(
        nodes.map((node) => [
          node.id,
          coordinates.get(node.id) ?? node.position,
        ]),
      ),
    );
  }

  /** 在连接合法时更新业务图，拖拽坐标保持原值。 */
  function connect(connection: Connection) {
    if (!editable || !allowedConnection(graph, operators, connection)) return;
    onEdit({
      ...graph,
      edges: [
        ...graph.edges,
        {
          from: connection.source + "." + connection.sourceHandle,
          to: connection.target + "." + connection.targetHandle,
        },
      ],
    });
  }

  /** 在空白画布上锚定菜单，画布坐标用于随后放置节点。 */
  function openMenu(client: XYPosition, source?: AddMenu["source"]) {
    const bounds = stage.current?.getBoundingClientRect();
    if (!editable || pan || !instance || !bounds) return;
    toolbar.onClosePalette();
    setMenu({
      point: { x: client.x - bounds.x, y: client.y - bounds.y },
      position: instance.screenToFlowPosition(client),
      source,
    });
  }

  /** 只在输出线拖到空白处时建议下游；无效端口和合法连线不弹菜单。 */
  const finishConnection: OnConnectEnd = (event, state) => {
    const handle = state.fromHandle;
    if (
      state.isValid ||
      state.toHandle ||
      handle?.type !== "source" ||
      !handle.id
    )
      return;
    const pointer = "changedTouches" in event ? event.changedTouches[0] : event;
    if (!pointer) return;
    const target = document.elementFromPoint(pointer.clientX, pointer.clientY);
    if (
      !target?.classList.contains("react-flow__pane") ||
      !stage.current?.contains(target)
    )
      return;
    openMenu(
      { x: pointer.clientX, y: pointer.clientY },
      { node: handle.nodeId, port: handle.id },
    );
  };

  /** 放置节点；有来源时将节点与连线作为一次草稿编辑和一次撤销。 */
  function insert(operator: Operator, input?: string) {
    if (!menu || !editable || pan) return;
    const id = crypto.randomUUID();
    const next: Graph = {
      ...graph,
      nodes: [
        ...graph.nodes,
        { id, operator_id: operator.operator_id, version: operator.version },
      ],
    };
    if (menu.source) {
      if (!input) return;
      const link = {
        source: menu.source.node,
        sourceHandle: menu.source.port,
        target: id,
        targetHandle: input,
      };
      if (!allowedConnection(next, operators, link)) return;
      next.edges = [
        ...graph.edges,
        { from: link.source + "." + link.sourceHandle, to: id + "." + input },
      ];
    }
    const current = Object.fromEntries(
      nodes.map((node) => [node.id, node.position]),
    );
    commitPositions({ ...current, [id]: menu.position });
    onEdit(next);
    onCreated(id);
    closeMenu(true);
  }

  /** 主动关闭时把焦点移回画布；点击其他控件时保留新焦点。 */
  function closeMenu(restoreFocus: boolean) {
    setMenu(undefined);
    if (restoreFocus) stage.current?.focus();
  }

  const sourceNode =
    menu?.source && definition(graph, operators, menu.source.node);
  const output =
    sourceNode && menu?.source && sourceNode.outputs[menu.source.port];
  const candidates = menu?.source
    ? nodeCatalog.items.flatMap((operator) =>
        Object.entries(operator.inputs)
          .filter(
            ([, port]) =>
              sourceNode &&
              output &&
              allowsEvidenceLink(sourceNode, operator) &&
              compatiblePorts(output, port),
          )
          .map(([input]) => ({ operator, input })),
      )
    : undefined;

  /** 保存整理后的本地坐标并让新的布局进入视野。 */
  function arrange(direction: "horizontal" | "vertical") {
    commitPositions(arrangedPositions(graph, direction));
    void instance?.fitView({ maxZoom: 1, duration: 250 });
  }

  if (!ready)
    return (
      <p className="empty-canvas" role="status">
        正在载入画布布局…
      </p>
    );

  return (
    <div
      className="flow-stage"
      aria-label="工作流画布"
      tabIndex={-1}
      ref={stage}
    >
      <ReactFlow
        colorMode="dark"
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        onInit={setInstance}
        nodesDraggable={!pan}
        elementsSelectable={!pan}
        edgesReconnectable={false}
        className={pan ? "canvas-pan-mode" : undefined}
        isValidConnection={(link) => allowedConnection(graph, operators, link)}
        onNodesChange={updatePositions}
        onConnect={connect}
        onConnectEnd={finishConnection}
        edgesFocusable={editable}
        onEdgesChange={updateEdges}
        onBeforeDelete={async ({ edges }) =>
          editable ? { nodes: [], edges } : false
        }
        onNodeDragStop={stopDrag}
        nodesConnectable={editable && !pan}
        deleteKeyCode={["Backspace", "Delete"]}
        onNodeClick={(_event, node) => {
          closeMenu(false);
          if (!pan) onSelect(node.id);
        }}
        onPaneContextMenu={(event) => {
          if (!editable || pan) return;
          event.preventDefault();
          openMenu({ x: event.clientX, y: event.clientY });
        }}
        onPaneClick={() => {
          onSelect("");
          toolbar.onClosePalette();
        }}
        fitView
        fitViewOptions={{ maxZoom: 1 }}
        minZoom={0.25}
      >
        {grid && <Background gap={20} size={1} />}
        <CanvasToolbar
          {...toolbar}
          onAdd={() => {
            closeMenu(false);
            toolbar.onAdd();
          }}
          editable={editable}
          onLayout={arrange}
          grid={grid}
          onGrid={() => setGrid(!grid)}
          pan={pan}
          onPan={() => {
            closeMenu(false);
            if (!pan) onSelect("");
            setPan(!pan);
          }}
        />
        {editorCard && (
          <CanvasNodeEditor key={selected} nodeId={selected}>
            {editorCard}
          </CanvasNodeEditor>
        )}
      </ReactFlow>
      {menu && editable && (
        <CanvasAddMenu
          key={
            menu.point.x + ":" + menu.point.y + ":" + (menu.source?.node ?? "")
          }
          point={menu.point}
          catalog={nodeCatalog}
          candidates={candidates}
          onAdd={insert}
          onClose={closeMenu}
        />
      )}
      {!retained && (
        <p className="canvas-layout-warning" role="status">
          浏览器无法保存本地布局
        </p>
      )}
      {!nodes.length && !toolbar.palette && !menu && (
        <div className="empty-canvas">
          <p>添加「数据集输入」，将录制接入工作流。</p>
        </div>
      )}
    </div>
  );
}
