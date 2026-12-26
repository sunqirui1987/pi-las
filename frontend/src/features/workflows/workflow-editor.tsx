/** 组装控制台草稿编辑体验，区分节点候选、已有节点和运行状态。 */
"use client";

import { useState } from "react";
import { PanelRight, SlidersHorizontal } from "lucide-react";
import { useRouter } from "next/navigation";
import type { Operator } from "../../adapters/operators/catalog";
import { ConfirmDialog } from "../../components/confirm-dialog";
import { Feedback } from "../../components/feedback";
import { CanvasHeader } from "./canvas-header";
import { NodePalette } from "./node-palette";
import { CanvasAssistant } from "./canvas-assistant";
import { WorkflowRun } from "./workflow-run";
import { RunHistory } from "./run-history";
import { GraphCanvas } from "./graph-canvas";
import { definition, nodeOf } from "./graph-connections";
import { NodeDetails } from "./node-details";
import { useDraftEditor } from "./use-draft-editor";
import { useCanvasAssistant } from "./use-canvas-assistant";
import { useWorkflowRun } from "./use-workflow-run";
import { useCanvasCatalog } from "./use-canvas-catalog";
import { useGraphHistory } from "./use-graph-history";

/** 装配草稿会话、算子库和画布，不把选区写进业务图。 */
export function WorkflowEditor({ id }: { id: string }) {
  const editor = useDraftEditor(id);
  const { nodeCatalog, definitions } = useCanvasCatalog();
  const router = useRouter();
  const [selected, setSelected] = useState("");
  const [assistantOpen, setAssistantOpen] = useState(false);
  const assistant = useCanvasAssistant(id);
  const [runPanel, setRunPanel] = useState<"submit" | "history">();
  const runOpen = runPanel === "submit";
  const run = useWorkflowRun(id, runOpen);
  const [library, setLibrary] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [confirmation, setConfirmation] = useState<
    "remove" | "reload" | "leave"
  >();
  const { graph, confirmed } = editor;
  const history = useGraphHistory(graph, editor.setGraph);
  if (editor.loading && !graph)
    return (
      <main className="page-content">
        <Feedback kind="loading">正在读取草稿…</Feedback>
      </main>
    );
  if (!confirmed || !graph)
    return (
      <main className="page-content">
        <Feedback
          kind="error"
          action={<button onClick={editor.reload}>重试</button>}
        >
          {editor.loadError}
        </Feedback>
      </main>
    );
  const node = graph.nodes.find((item) => item.id === selected);
  const entry = definition(graph, definitions, selected);
  const back = "/workflows";
  const editable = !editor.loading && !editor.applying;
  const draftReady =
    editable &&
    !editor.dirty &&
    !editor.saving &&
    !editor.publishing &&
    !editor.renaming &&
    !editor.conflict &&
    !editor.error;
  const status = editor.loading
    ? "正在读取草稿"
    : editor.conflict
      ? "草稿修订冲突"
      : editor.saving
        ? "保存中"
        : editor.error
          ? "保存失败"
          : editor.dirty
            ? "等待保存"
            : "草稿已保存";

  /** 添加确切的算子版本，生成独立的节点标识。 */
  function add(operator: Operator) {
    const id = crypto.randomUUID();
    history.edit((current) => ({
      ...current,
      nodes: [
        ...current.nodes,
        {
          id,
          operator_id: operator.operator_id,
          version: operator.version,
        },
      ],
    }));
    selectNewNode(id);
  }

  /** 高亮新节点，避免属性卡挡住下一条拖线的起点。 */
  function selectNewNode(id: string) {
    setSelected(id);
    setInspecting(false);
  }

  /** 删除选中节点与关联边，不影响其他节点。 */
  function remove() {
    history.edit((current) => ({
      nodes: current.nodes.filter((item) => item.id !== selected),
      edges: current.edges.filter(
        (edge) =>
          nodeOf(edge.from) !== selected && nodeOf(edge.to) !== selected,
      ),
    }));
    setSelected("");
    setInspecting(false);
  }

  /** 只更新一个声明字段，多行输入不会覆盖同节点的其他参数。 */
  function updateParameter(name: string, value: unknown) {
    history.edit(
      (current) => ({
        ...current,
        nodes: current.nodes.map((item) => {
          if (item.id !== selected) return item;
          const parameters = { ...item.parameters };
          if (value === undefined) {
            delete parameters[name];
          } else {
            parameters[name] = value;
          }
          return { ...item, parameters };
        }),
      }),
      selected + "." + name,
    );
  }

  /** 切换当前账号的算子库，不沿用上一次搜索。 */
  function openLibrary() {
    setLibrary((open) => !open);
  }

  /** 退出节点编辑时结束连续输入的撤销分组。 */
  function closeInspector() {
    history.finishField();
    setInspecting(false);
  }

  /** 提交候选后记下应用前的草稿，让用户仍可在画布撤销。 */
  async function applySuggestion(candidate: string, revision: number) {
    if (!graph) return;
    await editor.applyCandidate(revision, () =>
      assistant.api.apply(candidate, revision),
    );
    history.record(graph);
  }

  /** 主动重新加载时不允许使用基于旧服务器图的撤销历史。 */
  function reloadRemote() {
    history.clear();
    editor.reload();
  }

  /** 明确询问后才用服务器稿替换本地未保存改动。 */
  function reload() {
    if (editor.dirty) {
      setConfirmation("reload");
    } else {
      reloadRemote();
    }
  }

  /** 离开编辑器前提醒用户还没有提交的草稿。 */
  function confirmLeave(event: React.MouseEvent<HTMLAnchorElement>) {
    if (!editor.dirty) return;
    event.preventDefault();
    setConfirmation("leave");
  }

  const confirmActions = {
    remove: {
      title: "删除节点",
      description: "该节点和它的连线将被移除，其他节点会保留。",
      label: "删除节点",
      run: remove,
    },
    reload: {
      title: "重新读取草稿",
      description: "成功读取后将放弃本地未保存的编辑；读取失败时仍会保留。",
      label: "重新读取",
      run: reloadRemote,
    },
    leave: {
      title: "离开画布",
      description: "草稿还有未保存的编辑，离开后可能丢失。",
      label: "离开画布",
      run: () => router.push(back),
    },
  };

  return (
    <main className="editor">
      <CanvasHeader
        name={confirmed.name}
        revision={confirmed.revision}
        version={confirmed.latest_version}
        status={status}
        renameDisabled={!editable}
        publishDisabled={!draftReady}
        publishing={editor.publishing}
        onLeave={confirmLeave}
        onRename={editor.rename}
        onPublish={() => void editor.publish()}
        onRun={() => setRunPanel("submit")}
        onRunHistory={() => setRunPanel("history")}
      />
      {(editor.error ||
        editor.loadError ||
        editor.publishError ||
        editor.conflict) && (
        <div className="editor-alert">
          <Feedback
            kind="error"
            action={
              editor.conflict ? (
                <button disabled={editor.loading} onClick={reload}>
                  查看最新草稿
                </button>
              ) : (
                editor.error && (
                  <button onClick={() => void editor.retry()}>重试保存</button>
                )
              )
            }
          >
            {editor.loadError ||
              editor.publishError ||
              editor.error ||
              "草稿修订冲突。"}
          </Feedback>
        </div>
      )}
      <div className="editor-body">
        <section className="canvas-workspace" aria-label="画布工作区">
          <GraphCanvas
            canvasId={id}
            graph={graph}
            nodeCatalog={nodeCatalog}
            definitions={definitions}
            selected={selected}
            onSelect={(nodeId) => {
              history.finishField();
              setSelected(nodeId);
              setInspecting(Boolean(nodeId));
            }}
            onEdit={(next) => history.edit(() => next)}
            onCreated={selectNewNode}
            editable={editable}
            toolbar={{
              onAdd: openLibrary,
              onClosePalette: () => setLibrary(false),
              palette: library
                ? (close) => (
                    <NodePalette
                      catalog={nodeCatalog}
                      editable={editable}
                      onAdd={(operator) => {
                        add(operator);
                        close();
                      }}
                      onClose={close}
                    />
                  )
                : undefined,
              onUndo: history.undo,
              onRedo: history.redo,
              canUndo: history.canUndo && editable,
              canRedo: history.canRedo && editable,
            }}
            editorCard={
              inspecting &&
              node &&
              entry && (
                <fieldset
                  disabled={!editable}
                  className="inspector-fields"
                  onBlur={history.finishField}
                >
                  <NodeDetails
                    node={node}
                    operator={entry}
                    references={graph.edges
                      .filter((edge) => nodeOf(edge.to) === node.id)
                      .map((edge) => {
                        const source = definition(
                          graph,
                          definitions,
                          nodeOf(edge.from),
                        );
                        return (
                          (source?.name ?? nodeOf(edge.from)) +
                          " · " +
                          edge.from.split(".")[1]
                        );
                      })}
                    onEdit={updateParameter}
                    onRemove={() => setConfirmation("remove")}
                    onClose={closeInspector}
                  />
                </fieldset>
              )
            }
          />
          {node && entry && !inspecting && (
            <button
              type="button"
              className="canvas-icon canvas-inspect"
              aria-label="节点属性"
              title="节点属性"
              onClick={() => setInspecting(true)}
            >
              <SlidersHorizontal size={18} aria-hidden />
            </button>
          )}
        </section>
        {!assistantOpen && (
          <button
            className="canvas-assistant-toggle"
            type="button"
            aria-label="画布助手"
            aria-expanded={false}
            onClick={() => {
              assistant.status.retry();
              setAssistantOpen(true);
            }}
          >
            <PanelRight size={17} aria-hidden />
            <span>画布助手</span>
          </button>
        )}
        <CanvasAssistant
          open={assistantOpen}
          assistant={assistant}
          revision={confirmed.revision}
          selection={
            node && { id: node.id, title: entry?.name ?? node.operator_id }
          }
          draftReady={draftReady}
          onApply={applySuggestion}
          onClose={() => setAssistantOpen(false)}
        />
      </div>
      {runOpen && (
        <WorkflowRun
          state={run}
          latest={confirmed.latest_version}
          onClose={() => setRunPanel(undefined)}
        />
      )}
      {runPanel === "history" && (
        <RunHistory workflow={id} onClose={() => setRunPanel(undefined)} />
      )}
      {confirmation && (
        <ConfirmDialog
          title={confirmActions[confirmation].title}
          description={confirmActions[confirmation].description}
          label={confirmActions[confirmation].label}
          onClose={() => setConfirmation(undefined)}
          onConfirm={confirmActions[confirmation].run}
        />
      )}
    </main>
  );
}
