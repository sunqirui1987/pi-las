/** 装配工作流画布、节点属性和本人运行记录。 */
"use client";

import { CircleAlert, X } from "lucide-react";
import { useCallback, useRef, useState } from "react";
import {
  getFlow,
  listNodes,
  listRuns,
  type RunMode,
  type Workflow,
  type Run,
  type WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { Canvas } from "./canvas";
import { CanvasButton, StudioHeader } from "./canvas-chrome";
import { InputDatasetSettings, OutputDatasetSettings } from "./canvas-datasets";
import { NodeBindings } from "./node-bindings";
import { useBindingChoices } from "./use-binding-choices";
import { NodeInspector } from "./node-inspector";
import { RunOverview } from "./run-progress";
import { RunHistory } from "./run-panel";
import { runModeText, summarizeRun, isHistoricalRun } from "./run-status";
import { useWorkflowEditor } from "./use-workflow-editor";
import {
  useRunReceipt,
  usePreflight,
  useWorkflowInputs,
  useWorkflowSubmit,
} from "./use-workflow-run";

/** 加载最后保存的工作流，运行记录在画布上方打开。 */
export function WorkflowPageContent({ id, run }: { id: string; run: string }) {
  const load = useCallback((signal: AbortSignal) => getFlow(id, signal), [id]);
  const resource = useResource(load);
  const item = resource.value;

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

/** 编排画布占满窗口，按当前选择展示配置或回执。 */
function WorkflowEditor({
  initial,
  initialRun,
}: {
  initial: Workflow;
  initialRun: string;
}) {
  const availableNodes = useResource(listNodes);
  const [historyRun, setHistoryRun] = useState<string>();
  const nodeCatalog = availableNodes.value?.items ?? [];
  const item = initial;
  const [chosenDataset, setChosenDataset] = useState<string>();
  const [accepted, setAccepted] = useState<Run>();
  const [viewRun, setViewRun] = useState("");
  // 提示可以关闭，但在拿到新回执前，上一份结果仍属于历史运行。
  const [submittedWithoutReceipt, setSubmittedWithoutReceipt] = useState(false);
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
  const editor = useWorkflowEditor(initial);
  const { graph, selected, selectedID, nodeDetail } = editor;
  const details = nodeDetail.value;
  const execution = useWorkflowSubmit(item.workflow_id);
  const datasetID = chosenDataset ?? currentRun?.input_dataset_id ?? "";
  const inputs = useWorkflowInputs();
  const bindings = useBindingChoices(graph, selected?.id ?? "", datasetID);
  const dataset = inputs.value?.find((entry) => entry.dataset_id === datasetID);
  const preparing = useRef(false);
  const [parallelism, setParallelism] = useState(2);
  const [runBusy, setRunBusy] = useState(false);
  const active =
    currentRun?.status === "PENDING" || currentRun?.status === "RUNNING";
  const runUnavailable = runBusy || active;
  const preview = usePreflight(
    item.workflow_id,
    dataset && !editor.unsaved && !active
      ? {
          revision: editor.revision,
          dataset_id: datasetID,
          mode: "all",
          parallelism,
        }
      : undefined,
  );
  const estimate = preview.value;
  const issue = estimate?.issues[0];
  const editable = !runBusy;
  const conflict = editor.status === "conflict";
  const error =
    execution.problem?.message ||
    (conflict
      ? "工作流已在其他页面更新。当前编辑仍在，请先保留改动，再刷新读取新版。"
      : editor.error);
  const input = selectedID === "input";
  const endpoint = input || selectedID === "output";
  const nodeName = nodeCatalog.find(
    (entry) => entry.node_id === selected?.ref.node_id,
  )?.name;
  const swappable =
    selected &&
    nodeCatalog.find(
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
      nodeCatalog.find((node) => node.node_id === problemNode.ref.node_id)
        ?.name ||
      problemNode.id);
  const activeRunID = execution.problem?.run_id;
  const selectedSummary =
    details ??
    nodeCatalog.find(
      (node) =>
        node.node_id === selected?.ref.node_id &&
        node.version === selected?.ref.version,
    );
  const ready = selectedSummary?.ready ?? true;
  const nodeBlocked = !ready
    ? selectedSummary?.blocked_by || "暂不可运行"
    : undefined;
  const intentNode = graph.nodes.find((node) => node.id === intent.target);
  const intentNodeName =
    intentNode?.name ||
    nodeCatalog.find((node) => node.node_id === intentNode?.ref.node_id)?.name;
  const inputAction = intentNode
    ? runModeText[intent.mode] + " · " + (intentNodeName || "目标节点")
    : "从此运行";

  const previousResult = isHistoricalRun(
    currentRun,
    datasetID,
    editor.revision,
    editor.unsaved,
    submittedWithoutReceipt,
  );
  const progress = currentRun && summarizeRun(currentRun);
  const inspecting = !!selected || endpoint;
  const inspectedProgress = progress?.cards.get(selectedID);
  const selectedName =
    selected?.name || details?.name || nodeName || "工作节点";
  const hasResults = inspectedProgress?.total !== undefined;
  const showResults =
    !previousResult &&
    (currentRun?.target_node_id === selectedID ||
      (hasResults && (active || inspectedProgress.phase === "failed")));
  const receiptError = receipt.error || latest.error;

  /** 在地址保留明确选择的本人回执。 */
  function showReceipt(id: string) {
    setSubmittedWithoutReceipt(false);
    setViewRun(id);
    const url = new URL(window.location.href);
    url.searchParams.set("run", id);
    window.history.replaceState(null, "", url);
  }

  /** 缺少数据集时保留执行范围，受理后定位执行目标。 */
  async function run(mode: RunMode = "all", target?: string, resume?: string) {
    if (preparing.current) return;
    if (active) {
      setHistoryRun(runID);
      return;
    }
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
      setSubmittedWithoutReceipt(true);
      const result = await execution.submit(
        {
          revision,
          dataset_id: dataset.dataset_id,
          mode,
          target_node_id: target,
          parallelism,
          resume_run_id: resume,
        },
        mode === "all" && !resume && revision === editor.revision
          ? estimate?.basis
          : undefined,
      );
      if (!result) {
        preview.refresh();
      }
      if (!result || window.location.href !== url.href) return;
      setAccepted(result);
      showReceipt(result.run_id);
      // 整链执行时保留完整画布，局部执行时直接打开目标节点的回执。
      editor.select(target ?? "");
      setReveal(target ? { id: target } : undefined);
    } finally {
      preparing.current = false;
      setRunBusy(false);
    }
  }

  /** 定位当前执行或报错的节点，保留原提交范围。 */
  function locateNode(id: string) {
    editor.select(id);
    setReveal({ id });
  }

  /** 直接打开输入节点时，默认从数据源运行整个工作流。 */
  function selectCard(id: string) {
    if (id === "input") setIntent({ mode: "all" });
    editor.select(id);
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
              steps: node.steps,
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
          busy={editor.writing}
          saveStatus={editor.status}
          running={active}
          onNavigate={protectEdits}
          onOpenHistory={() => setHistoryRun("")}
          onName={editor.setName}
          onSave={() => void editor.flush()}
          onRun={() => void run()}
          runBusy={runBusy}
        />
        <div className="studio-body">
          {receiptError ? (
            <div className="studio-receipt-error" role="alert">
              {receiptError}
              <button
                type="button"
                onClick={receipt.error ? receipt.refresh : latest.retry}
              >
                重试
              </button>
            </div>
          ) : (
            currentRun &&
            progress && (
              <RunOverview
                onResume={
                  !runUnavailable &&
                  datasetID === currentRun.input_dataset_id &&
                  !editor.unsaved
                    ? () => void run("all", undefined, currentRun.run_id)
                    : undefined
                }
                run={currentRun}
                progress={progress}
                historical={previousResult}
                onLocate={locateNode}
                onNavigate={protectEdits}
              />
            )
          )}
          {!active && dataset && !editor.unsaved && (
            <section
              className="studio-estimate"
              aria-label="整链预检"
              role="status"
            >
              {preview.error ? (
                <>
                  <span>{preview.error}</span>
                  <button type="button" onClick={preview.retry}>
                    重新预检
                  </button>
                </>
              ) : estimate?.runnable ? (
                <>
                  <span>
                    全部运行 · {estimate.episodes} 条 Episode ·{" "}
                    {estimate.expanded_steps} 步 · 最多外发{" "}
                    {estimate.max_submissions} 次 · 复用 {estimate.reused_steps}{" "}
                    步
                  </span>
                  {issue && (
                    <small title={issue.message}>
                      有 {estimate.issues.length} 项待上游返回后校验
                    </small>
                  )}
                </>
              ) : (
                <>
                  <span>{issue?.message ?? "正在预检…"}</span>
                  {issue?.node_id && (
                    <button
                      type="button"
                      onClick={() => locateNode(issue.node_id!)}
                    >
                      定位节点
                    </button>
                  )}
                </>
              )}
            </section>
          )}
          <div className="studio-workspace" data-inspecting={inspecting}>
            <Canvas
              graph={graph}
              nodeCatalog={nodeCatalog}
              nodesError={availableNodes.error}
              selected={selectedID}
              editable={editable}
              canUndo={editor.canUndo}
              canRedo={editor.canRedo}
              inputNote={dataset?.display_name || dataset?.name}
              episodeCount={dataset?.episodes}
              progress={previousResult || receiptError ? undefined : progress}
              queued={
                currentRun?.status === "PENDING" &&
                !currentRun.layout &&
                !previousResult
              }
              problemNodeID={problemNode?.id}
              selectedSummary={selectedSummary}
              reveal={reveal}
              onChange={editor.setGraph}
              onInsert={editor.insert}
              onSelect={selectCard}
              onNavigate={protectEdits}
              onRetryNodes={availableNodes.retry}
              onUndo={editor.undo}
              onRedo={editor.redo}
            />
            {inspecting && (
              <NodeInspector
                key={selectedID + ":" + runID}
                id={selectedID}
                name={
                  endpoint
                    ? input
                      ? "输入数据集"
                      : "输出数据集"
                    : selectedName
                }
                version={selected?.ref.version}
                progress={inspectedProgress}
                run={currentRun}
                historical={previousResult}
                startWithResult={showResults}
                busy={runUnavailable}
                blocked={nodeBlocked}
                onClose={() => editor.select("")}
                onRun={(mode) => void run(mode, selectedID)}
              >
                {input && (
                  <InputDatasetSettings
                    parallelism={parallelism}
                    onParallelism={setParallelism}
                    datasets={inputs}
                    episodes={
                      previousResult ? undefined : currentRun?.layout?.episodes
                    }
                    datasetID={datasetID}
                    busy={runUnavailable}
                    onNavigate={protectEdits}
                    onSelect={setChosenDataset}
                    action={inputAction}
                    onRun={() =>
                      void run(intentNode ? intent.mode : "all", intentNode?.id)
                    }
                  />
                )}
                {selectedID === "output" && (
                  <OutputDatasetSettings
                    runID={runID}
                    receipt={receipt}
                    historical={previousResult}
                    busy={runUnavailable}
                    onRun={() => void run()}
                    onNavigate={protectEdits}
                    onOpenHistory={() => setHistoryRun("")}
                  />
                )}
                {selected && (
                  <>
                    {swappable && nodeDetail.error ? (
                      <p role="alert">
                        当前节点版本无法读取。升级到 v{swappable.version}{" "}
                        后，请重新核对每项输入来源再运行。
                      </p>
                    ) : (
                      <ResourceFeedback {...nodeDetail} />
                    )}
                    {details?.spec.parameters.map((field) => (
                      <label key={field}>
                        {field}
                        <input
                          maxLength={16000}
                          disabled={!editable}
                          value={selected.parameters?.[field] ?? ""}
                          onBlur={editor.finishParameter}
                          onChange={(event) =>
                            editor.parameter(
                              selected,
                              field,
                              event.target.value,
                            )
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
                          cameras={bindings.cameras}
                          editable={editable}
                          onBinding={(step, target) =>
                            editor.binding(selected, step, target)
                          }
                          onFinish={editor.finishParameter}
                        />
                      </>
                    )}
                    {editable && (
                      <div className="studio-node-maintenance">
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
                          className="danger"
                          onClick={() => editor.remove(selected.id)}
                        >
                          移除节点
                        </button>
                      </div>
                    )}
                  </>
                )}
              </NodeInspector>
            )}
          </div>
        </div>
        {error && (
          <div className="studio-toast" data-error>
            <CircleAlert size={17} aria-hidden />
            <div>
              <p role="alert">{error}</p>
              {problemName && <p>节点：{problemName}</p>}
              <div className="studio-toast-actions">
                {problemNode && (
                  <button
                    type="button"
                    onClick={() => locateNode(problemNode.id)}
                  >
                    定位节点
                  </button>
                )}
                {execution.problem?.code === "UPSTREAM_CACHE_MISSING" &&
                  intent.target && (
                    <button
                      type="button"
                      disabled={runUnavailable}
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
              </div>
            </div>
            {execution.problem && (
              <CanvasButton label="关闭提示" onClick={execution.clearError}>
                <X size={14} />
              </CanvasButton>
            )}
          </div>
        )}
      </main>
      {historyRun !== undefined && (
        <RunHistory
          name={editor.name}
          workflowID={item.workflow_id}
          run={historyRun}
          onClose={() => setHistoryRun(undefined)}
          onSelect={setHistoryRun}
          onNavigate={protectEdits}
        />
      )}
    </>
  );
}
