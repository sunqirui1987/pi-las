"use client";

import { X } from "lucide-react";
import Link from "next/link";
import { useCallback } from "react";
import { useRouter } from "next/navigation";
import {
  getFlow,
  listNodes,
  type Workflow,
  type WorkNodeSummary,
} from "../../adapters/workflows/workflows";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useResource } from "../shared/use-resource";
import { Canvas } from "./canvas";
import { CanvasButton, StudioHeader } from "./canvas-chrome";
import { RunPanel } from "./run-panel";
import { useWorkflowEditor } from "./use-workflow-editor";

/** 加载当前草稿或发布版本，运行记录使用独立页面。 */
export function WorkflowPageContent({
  id,
  version,
  history,
  run,
}: {
  id: string;
  version: number;
  history: boolean;
  run: string;
}) {
  const router = useRouter();
  const load = useCallback(
    (signal: AbortSignal) => {
      if (id === "new") {
        return Promise.resolve<Workflow>({
          workflow_id: "",
          name: "",
          editable: true,
          latest_version: 0,
          execution_enabled: false,
          graph: { nodes: [], edges: [] },
        });
      }
      return getFlow(id, version, signal);
    },
    [id, version],
  );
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
  return <WorkflowEditor key={id + ":" + version} initial={item} />;
}

/** 编排画布占满窗口，节点参数仅在选中时浮出。 */
function WorkflowEditor({ initial }: { initial: Workflow }) {
  const editor = useWorkflowEditor(initial);
  const library = useResource(listNodes);
  const published = library.value?.items ?? [];
  const { item, graph, selected, selectedID, details } = editor;
  const draft = item.editable && !item.version;
  const editable = draft && !editor.busy;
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
            }
          : node,
      ),
    });
  }

  return (
    <main className="studio">
      <StudioHeader
        item={item}
        name={editor.name}
        editable={draft}
        busy={editor.busy}
        onName={editor.setName}
        onSave={(publish) => void editor.save(publish)}
      />
      <Canvas
        graph={graph}
        library={published}
        libraryError={library.error}
        selected={selectedID}
        editable={editable}
        canUndo={editor.canUndo}
        canRedo={editor.canRedo}
        onChange={editor.setGraph}
        onInsert={editor.insert}
        onSelect={editor.select}
        onRetryLibrary={library.retry}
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
            {endpoint && (
              <p>
                {input
                  ? "发起运行时选择要处理的数据集。"
                  : "运行成功后生成结果数据集，可在运行记录中打开。"}
              </p>
            )}
            {endpoint && item.workflow_id && (
              <Link href={"/workflows/" + item.workflow_id + "?tab=runs"}>
                打开运行记录
              </Link>
            )}
            {selected && (
              <>
                <p>工作节点 · v{selected.ref.version}</p>
                {editor.nodeError && <p role="alert">{editor.nodeError}</p>}
                {details?.blocked_by && <p>{details.blocked_by}</p>}
                {details && (
                  <ol aria-label="算子步骤">
                    {details.spec.steps.map((step, index) => (
                      <li key={index}>
                        {step.operator_id}@{step.version}
                      </li>
                    ))}
                  </ol>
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
                {editable && (
                  <div className="studio-inspector-actions">
                    {swappable && (
                      <button type="button" onClick={() => upgrade(swappable)}>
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
      {editor.error && (
        <p role="alert" className="studio-toast" data-error>
          {editor.error}
        </p>
      )}
      {editor.notice && (
        <p role="status" className="studio-toast">
          {editor.notice}
        </p>
      )}
    </main>
  );
}
