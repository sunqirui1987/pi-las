"use client";

import { X } from "lucide-react";
import { useCallback, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  getFlow,
  listNodes,
  listRuns,
  type RunMode,
  type Workflow,
  type Run,
  type WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { Canvas } from "./canvas";
import { CanvasButton, StudioHeader } from "./canvas-chrome";
import { InputDatasetSettings, OutputDatasetSettings } from "./canvas-datasets";
import { NodeLibrary } from "./node-library";
import { NodeBindings, useBindingChoices } from "./node-bindings";
import { NodeResults, nodeResultNote, runModeText } from "./node-results";
import { RunHistory, RunPanel } from "./run-panel";
import { runStatusText } from "./run-status";
import { useWorkflowEditor } from "./use-workflow-editor";
import {
  useRunReceipt,
  useWorkflowInputs,
  useWorkflowSubmit,
} from "./use-workflow-run";

/** 加载最后保存的工作流，运行记录使用独立页面。 */
export function WorkflowPageContent({
  id,
  history,
  run,
}: {
  id: string;
  history: boolean;
  run: string;
}) {
  const router = useRouter();
  const load = useCallback((signal: AbortSignal) => getFlow(id, signal), [id]);
  const resource = useResource(load);
  const item = resource.value;

  /** 将原回执写入地址，刷新后仍可查同一次运行。 */
  function selectRun(runID: string) {
    router.replace(
      "/workflows/" + id + "?tab=runs&run=" + encodeURIComponent(runID),
      { scroll: false },
    );
  }

  if (history) {
    return (
      <>
        <ResourceFeedback {...resource} />
        {item && <RunPanel flow={item} run={run} onSelect={selectRun} />}
      </>
    );
  }
  if (!item) {
    return (
      <main className="studio">
        <StudioHeader />
        <div className="studio-loading">
          <ResourceFeedback {...resource} />
        </div>
      </main>
    );
  }
  return <WorkflowEditor key={id} initial={item} initialRun={run} />;
}

/** 编排画布占满窗口，节点参数仅在选中时浮出。 */
function WorkflowEditor({
  initial,
  initialRun,
}: {
  initial: Workflow;
  initialRun: string;
}) {
  const library = useResource(listNodes);
  const [showLibrary, setShowLibrary] = useState(false);
  const [historyRun, setHistoryRun] = useState<string>();
  const published = library.value?.items ?? [];
  const item = initial;
  const [chosenDataset, setChosenDataset] = useState<string>();
  const [accepted, setAccepted] = useState<Run>();
  const [viewRun, setViewRun] = useState("");
  const [intent, setIntent] = useState<{ mode: RunMode; target?: string }>({
    mode: "all",
  });
  const [reveal, setReveal] = useState<{ id: string }>();
  const loadLatest = useCallback(
    async (signal: AbortSignal) => {
      if (viewRun || initialRun) return undefined;
      return (await listRuns(item.workflow_id, signal)).items[0]?.run_id;
    },
    [item.workflow_id, initialRun, viewRun],
  );
  const latest = useResource(loadLatest);
  const runID = viewRun || initialRun || latest.value || "";
  const receipt = useRunReceipt(item.workflow_id, runID, accepted);
  const currentRun = receipt.value;
  const target = currentRun?.target_node_id;
  const fallbackSelection =
    target && initial.graph.nodes.some((node) => node.id === target)
      ? target
      : "output";
  const editor = useWorkflowEditor(
    initial,
    initialRun ? fallbackSelection : "",
  );
  const { graph, selected, selectedID, details } = editor;
  const execution = useWorkflowSubmit(item.workflow_id);
  const datasetID = chosenDataset ?? currentRun?.input_dataset_id ?? "";
  const inputs = useWorkflowInputs(selectedID === "input" || !!datasetID);
  const bindings = useBindingChoices(graph, selected?.id ?? "", datasetID);
  const dataset = inputs.value?.find((entry) => entry.dataset_id === datasetID);
  const preparing = useRef(false);
  const [runBusy, setRunBusy] = useState(false);
  const editable = item.editable && !runBusy;
  const conflict = editor.status === "conflict";
  const error =
    execution.problem?.message ||
    (conflict
      ? "工作流已在其他页面更新。当前编辑仍在，请先保留改动，再刷新读取新版。"
      : editor.error);
  const input = selectedID === "input";
  const endpoint = input || selectedID === "output";
  const nodeName = published.find(
    (entry) => entry.node_id === selected?.ref.node_id,
  )?.name;
  const swappable =
    selected &&
    published.find(
      (node) =>
        node.node_id === selected.ref.node_id &&
        node.version > selected.ref.version,
    );
  const problemNode = graph.nodes.find(
    (node) => node.id === execution.problem?.node_id,
  );
  const problemName =
    problemNode &&
    (problemNode.name ||
      published.find((node) => node.node_id === problemNode.ref.node_id)
        ?.name ||
      problemNode.id);
  const activeRunID = execution.problem?.run_id;

  const previousResult =
    currentRun &&
    (currentRun.input_dataset_id !== datasetID ||
      currentRun.revision !== editor.revision ||
      editor.unsaved);
  const notes = currentRun
    ? Object.fromEntries(
        graph.nodes.map((node) => {
          const note = nodeResultNote(currentRun, node.id);
          return [node.id, note && previousResult ? "历史 · " + note : note];
        }),
      )
    : undefined;

  /** 在地址保留明确选择的本人回执。 */
  function showReceipt(id: string) {
    setViewRun(id);
    const url = new URL(window.location.href);
    url.searchParams.set("run", id);
    window.history.replaceState(null, "", url);
  }

  /** 缺少数据集时保留执行范围，受理后定位执行目标。 */
  async function run(mode: RunMode = "all", target?: string) {
    if (preparing.current) return;
    execution.clearError();
    setIntent({ mode, target });
    if (!dataset || inputs.error) {
      editor.select("input");
      setReveal({ id: "input" });
      return;
    }
    preparing.current = true;
    setRunBusy(true);
    const url = new URL(window.location.href);
    try {
      const revision = await editor.flush();
      if (revision === undefined || window.location.href !== url.href) return;
      const result = await execution.submit({
        revision,
        dataset_id: dataset.dataset_id,
        mode,
        target_node_id: target,
      });
      if (!result || window.location.href !== url.href) return;
      setAccepted(result);
      showReceipt(result.run_id);
      const focus = target ?? "output";
      editor.select(focus);
      setReveal({ id: focus });
    } finally {
      preparing.current = false;
      setRunBusy(false);
    }
  }

  /** 打开冲突提示返回的本人在途回执。 */
  function showActive(id: string) {
    showReceipt(id);
    execution.clearError();
    setHistoryRun(id);
  }

  /** 只有明确离开时才丢弃仍未保存的编辑。 */
  function protectEdits(event: { preventDefault: () => void }) {
    if (
      editor.unsaved &&
      !window.confirm("还有未保存的改动，确定离开画布吗？")
    ) {
      event.preventDefault();
    }
  }

  /** 显式切换节点版本，清除旧版本参数并保留可撤销性。 */
  function upgrade(version: WorkNodeSummary) {
    editor.setGraph({
      ...graph,
      nodes: graph.nodes.map((node) =>
        node.id === selectedID
          ? {
              ...node,
              ref: { node_id: version.node_id, version: version.version },
              parameters: {},
              bindings: {},
            }
          : node,
      ),
    });
  }

  return (
    <>
      <main className="studio">
        <StudioHeader
          item={item}
          name={editor.name}
          editable={item.editable}
          busy={editor.writing}
          saveStatus={editor.status}
          onNavigate={protectEdits}
          onOpenHistory={() => setHistoryRun("")}
          onName={editor.setName}
          onSave={() => void editor.flush()}
          onRun={() => void run()}
          runBusy={runBusy}
        />
        <Canvas
          graph={graph}
          library={published}
          libraryError={library.error}
          selected={selectedID}
          editable={editable}
          canUndo={editor.canUndo}
          canRedo={editor.canRedo}
          inputNote={dataset?.display_name || dataset?.name}
          outputNote={
            currentRun?.mode === "all"
              ? runStatusText[currentRun.status]
              : undefined
          }
          nodeNotes={notes}
          reveal={reveal}
          onChange={editor.setGraph}
          onInsert={editor.insert}
          onSelect={editor.select}
          onRetryLibrary={library.retry}
          onOpenLibrary={() => setShowLibrary(true)}
          onUndo={editor.undo}
          onRedo={editor.redo}
        >
          {(selected || endpoint) && (
            <aside
              className="studio-popover studio-inspector"
              aria-label="节点属性"
              onKeyDown={(event) => {
                if (event.key === "Escape") editor.select("");
              }}
            >
              <div className="studio-menu-title">
                <h2>
                  {endpoint
                    ? input
                      ? "输入数据集"
                      : "输出数据集"
                    : (details?.name ?? nodeName ?? "工作节点")}
                </h2>
                <CanvasButton
                  label="关闭节点属性"
                  onClick={() => editor.select("")}
                >
                  <X size={16} />
                </CanvasButton>
              </div>
              {input && (
                <InputDatasetSettings
                  datasets={inputs}
                  datasetID={datasetID}
                  busy={runBusy}
                  onNavigate={protectEdits}
                  onSelect={setChosenDataset}
                  action={runModeText[intent.mode]}
                  onRun={() => void run(intent.mode, intent.target)}
                />
              )}
              {selectedID === "output" && (
                <OutputDatasetSettings
                  runID={runID}
                  receipt={receipt}
                  onNavigate={protectEdits}
                  onOpenHistory={() => setHistoryRun(runID)}
                />
              )}
              {selected && (
                <>
                  <p>工作节点 · v{selected.ref.version}</p>
                  {editor.nodeError && <p role="alert">{editor.nodeError}</p>}
                  {details?.blocked_by && <p>{details.blocked_by}</p>}
                  <div className="studio-inspector-actions">
                    <button
                      type="button"
                      disabled={runBusy || !details?.ready}
                      onClick={() => void run("node", selected.id)}
                    >
                      运行此节点
                    </button>
                    <button
                      type="button"
                      disabled={runBusy || !details?.ready}
                      onClick={() => void run("through", selected.id)}
                    >
                      运行至此
                    </button>
                  </div>
                  {currentRun?.layout?.nodes.some(
                    (node) => node.id === selectedID,
                  ) && (
                    <details
                      key={runID + ":" + selectedID}
                      open={
                        (accepted?.run_id === runID || initialRun === runID) &&
                        selectedID === currentRun.target_node_id
                      }
                      className="studio-node-receipt"
                    >
                      <summary>
                        {previousResult ? "查看历史结果" : "查看本次结果"}
                      </summary>
                      <NodeResults run={currentRun} nodeID={selectedID} />
                    </details>
                  )}
                  {details?.spec.parameters.map((field) => (
                    <label key={field}>
                      {field}
                      <input
                        maxLength={80}
                        disabled={!editable}
                        value={selected.parameters?.[field] ?? ""}
                        onBlur={editor.finishParameter}
                        onChange={(event) =>
                          editor.parameter(selected, field, event.target.value)
                        }
                      />
                    </label>
                  ))}
                  {details && (
                    <>
                      {bindings.error && (
                        <ResourceFeedback
                          error={bindings.error}
                          retry={bindings.retry}
                          loading={false}
                        />
                      )}
                      <NodeBindings
                        node={selected}
                        spec={details.spec}
                        contracts={details.fields}
                        choices={bindings.choices}
                        editable={editable}
                        onBinding={(field, binding) =>
                          editor.binding(selected, field, binding)
                        }
                        onFinish={editor.finishParameter}
                      />
                    </>
                  )}
                  {editable && (
                    <div className="studio-inspector-actions">
                      {swappable && (
                        <button
                          type="button"
                          onClick={() => upgrade(swappable)}
                        >
                          升级到 v{swappable.version}
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => editor.remove(selected.id)}
                      >
                        移除节点
                      </button>
                    </div>
                  )}
                </>
              )}
            </aside>
          )}
        </Canvas>
        {error && (
          <div className="studio-toast" data-error>
            <p role="alert">{error}</p>
            {problemName && <p>节点：{problemName}</p>}
            {execution.problem?.code === "UPSTREAM_CACHE_MISSING" &&
              intent.target && (
                <button
                  type="button"
                  disabled={runBusy}
                  onClick={() => void run("through", intent.target)}
                >
                  运行至此
                </button>
              )}
            {activeRunID && (
              <button type="button" onClick={() => showActive(activeRunID)}>
                查看进行中的运行
              </button>
            )}
            {execution.problem && (
              <CanvasButton label="关闭提示" onClick={execution.clearError}>
                <X size={14} />
              </CanvasButton>
            )}
          </div>
        )}
      </main>
      {historyRun !== undefined && (
        <Modal
          title="运行记录"
          description={
            editor.name + " · 查看你发起的运行、步骤状态和结果数据集。"
          }
          wide
          onClose={() => setHistoryRun(undefined)}
        >
          <RunHistory
            workflowID={item.workflow_id}
            run={historyRun}
            onSelect={setHistoryRun}
            onNavigate={protectEdits}
          />
        </Modal>
      )}
      {showLibrary && (
        <NodeLibrary
          nodes={library.value?.items}
          loading={library.loading}
          error={library.error}
          onRetry={library.retry}
          onRefresh={library.refresh}
          onClose={() => setShowLibrary(false)}
        />
      )}
    </>
  );
}
