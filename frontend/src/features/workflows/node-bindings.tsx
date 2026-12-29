/** 画布实例按算子契约配置逐条输入，目录和数据集预览只负责列出可用的来源。 */
import { useCallback } from "react";
import { getDatasetPreview } from "../../adapters/datasets/datasets";
import {
  getNode,
  type FieldContract,
  type FlowNode,
  type Graph,
  type InputBinding,
  type NodeSpec,
} from "../../adapters/workflows/workflows";
import { useResource } from "../shared/use-resource";

/** 一个可选择的步骤输入，显示名和稳定引用分开。 */
type Choice = { label: string; binding: InputBinding };

/** 沿真实连线读取上游节点和当前数据集的预览标注。 */
export function useBindingChoices(
  graph: Graph,
  nodeID: string,
  datasetID: string,
) {
  const previous = new Map(graph.edges.map((edge) => [edge.to, edge.from]));
  const chain: FlowNode[] = [];
  for (
    let id = previous.get(nodeID);
    id && id !== "input";
    id = previous.get(id)
  ) {
    const node = graph.nodes.find((item) => item.id === id);
    if (!node || chain.some((item) => item.id === id)) break;
    chain.unshift(node);
  }
  const address = JSON.stringify(chain.map(({ id, ref }) => ({ id, ref })));
  const loadUpstream = useCallback(
    async (signal: AbortSignal) => {
      const refs = JSON.parse(address) as Pick<FlowNode, "id" | "ref">[];
      const groups = await Promise.all(
        refs.map(async ({ id, ref }) => {
          const node = await getNode(ref.node_id, ref.version, signal);
          if (!node.ready) return [];
          return node.fields.map((step): Choice => ({
            label:
              "上游 · " +
              node.name +
              " [" +
              id.slice(-6) +
              "] · " +
              step.output,
            binding: { source: "upstream", node_id: id, field: step.output },
          }));
        }),
      );
      return groups.flat();
    },
    [address],
  );
  const annotationDataset = nodeID ? datasetID : "";
  const loadAnnotations = useCallback(
    async (signal: AbortSignal) => {
      if (!annotationDataset) return { choices: [], cameras: [] };
      const preview = await getDatasetPreview(annotationDataset, 1, signal);
      const annotations = new Map(
        preview.samples.flatMap((sample) =>
          (sample.annotations ?? []).map((item) => [item.id, item] as const),
        ),
      );
      const choices = [...annotations.values()].map((item): Choice => ({
        label:
          "标注 · " +
          item.node +
          " · " +
          item.field +
          " [" +
          item.id
            .split("/")
            .slice(0, 2)
            .map((part) => part.slice(-6))
            .join("/") +
          "]",
        binding: { source: "annotation", field: item.id },
      }));
      const cameras = [
        ...new Set(
          preview.samples.flatMap(({ episode }) =>
            episode.cameras.map((camera) => camera.camera_key),
          ),
        ),
      ];
      return { choices, cameras };
    },
    [annotationDataset],
  );
  const upstream = useResource(loadUpstream);
  const annotations = useResource(loadAnnotations);
  return {
    choices: [...(upstream.value ?? []), ...(annotations.value?.choices ?? [])],
    cameras: annotations.value?.cameras ?? [],
    error: upstream.error || annotations.error,
    retry: () => {
      if (upstream.error) upstream.retry();
      if (annotations.error) annotations.retry();
    },
  };
}

/** 把节点声明的来源映射为画布用语。 */
const defaultSources: Record<NodeSpec["steps"][number]["source"], string> = {
  episode: "Episode 编号",
  literal: "固定文本",
  parameter: "参数",
  previous: "此前步骤",
};

/** 说明默认绑定读取的具体内容，无法推断的值由用户明确指定。 */
function episodeSource(contract?: FieldContract) {
  if (contract?.input_type === "video") {
    return "逐条使用 Episode 片段";
  }
  switch (contract?.json_type) {
    case "array":
      return "Episode 任务列表（数组）";
    case "object":
      return "Episode 同名字段（JSON 对象）";
    case "integer":
    case "number":
      return "Episode 编号（数值）";
    case "boolean":
      return "请选择布尔值来源";
    case "null":
      return "逐条运行（无输入）";
    default:
      return "Episode 编号（文本）";
  }
}

/** 只比较选项定位字段，固定文本由单独的输入框编辑。 */
function sameChoice(a: InputBinding, b: InputBinding) {
  return (
    a.source === b.source && a.node_id === b.node_id && a.field === b.field
  );
}

/** 展示节点默认映射与当前实例的覆盖项。 */
export function NodeBindings({
  node,
  spec,
  contracts,
  choices,
  cameras,
  editable,
  onBinding,
  onFinish,
}: {
  node: FlowNode;
  spec: NodeSpec;
  contracts: FieldContract[];
  choices: Choice[];
  cameras: string[];
  editable: boolean;
  /** 修改指定步骤的实例绑定，undefined 恢复节点默认。 */
  onBinding: (field: string, binding?: InputBinding) => void;
  /** 固定文本失焦后结束本次编辑。 */
  onFinish: () => void;
}) {
  return (
    <div className="studio-dataset-form" aria-label="步骤输入绑定">
      {spec.steps.map((step, index) => {
        const contract = contracts.find((item) => item.output === step.output);
        const selected = node.bindings?.[step.output];
        const fallback = {
          source: step.source,
          field: step.field,
          text: step.text,
        };
        const effective = selected ?? fallback;
        const video = contract?.input_type === "video";
        const json = contract?.input_type === "json";
        const episodeLabel = episodeSource(contract);
        /** 修改视频参数时保留当前的来源和其余参数。 */
        function update(patch: Partial<InputBinding>) {
          onBinding(step.output, { ...effective, ...patch });
        }
        /** 更换来源时保留视频参数，清除旧来源的引用。 */
        function selectSource(value: string) {
          const source = options[Number(value)]?.binding ?? fallback;
          onBinding(
            step.output,
            video
              ? {
                  ...source,
                  camera: selected?.camera,
                  model: selected?.model,
                  view: selected?.view,
                  candidates: selected?.candidates,
                }
              : value === "default"
                ? undefined
                : source,
          );
        }
        const sources: Choice[] = [
          { label: episodeLabel, binding: { source: "episode" } },
          {
            label: video ? "固定提示" : json ? "固定 JSON" : "固定文本",
            binding: { source: "literal", text: "" },
          },
          ...spec.parameters.map((field): Choice => ({
            label: "参数 · " + field,
            binding: { source: "parameter", field },
          })),
          ...spec.steps.slice(0, index).map((prior): Choice => ({
            label: "此前步骤 · " + prior.output,
            binding: { source: "previous", field: prior.output },
          })),
          ...choices,
        ];
        // 相同来源只列一次。固定值仍允许覆盖代码中的默认文本。
        const options = sources.filter(
          (item) =>
            item.binding.source === "literal" ||
            !sameChoice(item.binding, fallback),
        );
        const useDefault =
          !selected ||
          (sameChoice(selected, fallback) && selected.text === fallback.text);
        if (
          !useDefault &&
          !options.some((item) => sameChoice(item.binding, selected))
        ) {
          options.push({
            label: "当前来源暂不可选 · " + selected.field,
            binding: selected,
          });
        }
        const value = !useDefault
          ? String(
              options.findIndex((item) => sameChoice(item.binding, selected)),
            )
          : "default";
        return (
          <div key={step.output} className="studio-binding">
            <header className="studio-step-heading">
              <strong title={step.operator_id}>
                {index + 1}. {contract?.operator_name || step.operator_id}
              </strong>
              <small>输出 · {step.output}</small>
            </header>
            {(!video || contract.prompt) && (
              <label>
                {video ? "补充提示来源" : "输入来源"}
                {contract?.json_type === "boolean" &&
                  effective.source === "episode" && (
                    <small>请绑定 true、false 或返回布尔值的上游字段。</small>
                  )}
                <select
                  disabled={!editable || !contract?.input_type}
                  value={value}
                  onChange={(event) => selectSource(event.target.value)}
                >
                  <option value="default">
                    默认 ·{" "}
                    {step.source === "episode"
                      ? episodeLabel
                      : defaultSources[step.source]}
                    {step.field ? " · " + step.field : ""}
                  </option>
                  {options.map((item, i) => (
                    <option key={i} value={i}>
                      {item.label}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {effective.source === "literal" && (
              <label>
                {video ? "固定提示" : json ? "固定 JSON" : "固定文本"}
                <textarea
                  maxLength={16000}
                  disabled={!editable}
                  value={effective.text ?? ""}
                  onBlur={onFinish}
                  onChange={(event) => update({ text: event.target.value })}
                />
              </label>
            )}
            {video && (
              <>
                <label>
                  视频机位
                  <small>逐条裁剪当前 Episode 的视频片段并发送给模型。</small>
                  <select
                    disabled={!editable}
                    value={selected?.camera ?? ""}
                    onChange={(event) => update({ camera: event.target.value })}
                  >
                    <option value="">各 Episode 的首个机位</option>
                    {selected?.camera && !cameras.includes(selected.camera) && (
                      <option value={selected.camera}>{selected.camera}</option>
                    )}
                    {cameras.map((camera) => (
                      <option key={camera} value={camera}>
                        {camera}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  模型 ID
                  <input
                    disabled={!editable}
                    maxLength={128}
                    value={selected?.model ?? ""}
                    placeholder="使用平台默认模型"
                    onBlur={onFinish}
                    onChange={(event) => update({ model: event.target.value })}
                  />
                </label>
                {contract.view && (
                  <label>
                    画面视角
                    <select
                      disabled={!editable}
                      value={selected?.view || "fixed_camera"}
                      onChange={(event) => update({ view: event.target.value })}
                    >
                      <option value="fixed_camera">固定机位</option>
                      <option value="head_mounted">头戴机位</option>
                    </select>
                  </label>
                )}
                {contract.candidates && (
                  <label>
                    SOP 候选步骤（每行一条）
                    <textarea
                      disabled={!editable}
                      maxLength={4000}
                      value={selected?.candidates?.join("\n") ?? ""}
                      placeholder="使用 Episode 的任务描述"
                      onBlur={onFinish}
                      onChange={(event) =>
                        update({ candidates: event.target.value.split("\n") })
                      }
                    />
                  </label>
                )}
              </>
            )}
            {contract?.action_segments && (
              <small className="muted">动作分段同步到结果时间轴。</small>
            )}
          </div>
        );
      })}
    </div>
  );
}
