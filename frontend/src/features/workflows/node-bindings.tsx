/** 画布实例按步骤绑定文本，目录和数据集预览只负责列出可用的来源。 */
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

/** 一个可选择的文本输入，显示名和稳定引用分开。 */
type Choice = { label: string; binding: InputBinding };

/** 沿真实连线读取上游配方和当前数据集的预览标注。 */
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
      if (!annotationDataset) return [];
      const preview = await getDatasetPreview(annotationDataset, 1, signal);
      const annotations = new Map(
        preview.samples.flatMap((sample) =>
          (sample.annotations ?? []).map((item) => [item.id, item] as const),
        ),
      );
      return [...annotations.values()].map((item): Choice => ({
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
    },
    [annotationDataset],
  );
  const upstream = useResource(loadUpstream);
  const annotations = useResource(loadAnnotations);
  return {
    choices: [...(upstream.value ?? []), ...(annotations.value ?? [])],
    error: upstream.error || annotations.error,
    retry: () => {
      if (upstream.error) upstream.retry();
      if (annotations.error) annotations.retry();
    },
  };
}

/** 把配方声明的来源映射为画布用语。 */
const defaultSources: Record<NodeSpec["steps"][number]["source"], string> = {
  episode: "Episode 编号",
  literal: "固定文本",
  parameter: "参数",
  previous: "此前步骤",
};

/** 只比较选项定位字段，固定文本由单独的输入框编辑。 */
function sameChoice(a: InputBinding, b: InputBinding) {
  return (
    a.source === b.source && a.node_id === b.node_id && a.field === b.field
  );
}

/** 展示配方默认映射与当前实例的覆盖项。 */
export function NodeBindings({
  node,
  spec,
  contracts,
  choices,
  editable,
  onBinding,
  onFinish,
}: {
  node: FlowNode;
  spec: NodeSpec;
  contracts: FieldContract[];
  choices: Choice[];
  editable: boolean;
  /** 修改指定步骤的实例绑定，undefined 恢复配方默认。 */
  onBinding: (field: string, binding?: InputBinding) => void;
  /** 固定文本失焦后结束本次编辑。 */
  onFinish: () => void;
}) {
  return (
    <div className="studio-dataset-form" aria-label="步骤输入绑定">
      {spec.steps.map((step, index) => {
        const contract = contracts.find((item) => item.output === step.output);
        const selected = node.bindings?.[step.output];
        const options: Choice[] = [
          { label: "Episode 编号（转为文本）", binding: { source: "episode" } },
          { label: "固定文本", binding: { source: "literal", text: "" } },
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
        if (
          selected &&
          !options.some((item) => sameChoice(item.binding, selected))
        ) {
          options.push({
            label: "当前来源暂不可选 · " + selected.field,
            binding: selected,
          });
        }
        const value = selected
          ? String(
              options.findIndex((item) => sameChoice(item.binding, selected)),
            )
          : "default";
        return (
          <div key={step.output} className="studio-binding">
            <label>
              {step.operator_id} → {step.output}
              {contract ? "（文本）" : "（未接入数据集）"}
              <select
                disabled={!editable || !contract}
                value={value}
                onChange={(event) =>
                  onBinding(
                    step.output,
                    options[Number(event.target.value)]?.binding,
                  )
                }
              >
                <option value="default">
                  配方默认 · {defaultSources[step.source]}
                  {step.field ? " · " + step.field : ""}
                </option>
                {options.map((item, i) => (
                  <option key={i} value={i}>
                    {item.label}
                  </option>
                ))}
              </select>
            </label>
            {selected?.source === "literal" && (
              <label>
                固定文本
                <input
                  maxLength={80}
                  disabled={!editable}
                  value={selected.text ?? ""}
                  onBlur={onFinish}
                  onChange={(event) =>
                    onBinding(step.output, {
                      source: "literal",
                      text: event.target.value,
                    })
                  }
                />
              </label>
            )}
          </div>
        );
      })}
    </div>
  );
}
