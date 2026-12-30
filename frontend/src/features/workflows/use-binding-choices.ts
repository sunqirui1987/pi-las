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
  type StepBinding,
  type SchemaField,
  type WorkflowTemplate,
} from "../../adapters/workflows/workflows";
import { ancestors, nodeLabel } from "./flow-data";
import { useResource } from "../shared/use-resource";

/** 一个可选择的步骤输入，显示名和稳定引用分开。 */
export type Choice = {
  label: string;
  field?: SchemaField;
  binding: Omit<InputBinding, "target">;
};

/** 只有已确定的模板才公开字段，切换模板后不复用旧选择。 */
export function activeTemplate(
  templates: WorkflowTemplate[],
  selection?: StepBinding,
) {
  if (!selection?.template && templates.length === 1) {
    return templates[0];
  }
  return templates.find((item) => item.id === selection?.template);
}

/** 将同条已声明的结果及其子字段转换成精确引用。 */
function outputChoices(
  node: FlowNode,
  spec: NodeSpec,
  contracts: FieldContract[],
) {
  const [step] = spec.steps;
  const [contract] = contracts;
  const selected = node.steps?.find((item) => item.key === step.key);
  const template = activeTemplate(contract.templates, selected);
  return (template?.outputs ?? []).map((field): Choice => ({
    label: (node.name ?? contract.operator_name) + " · " + field.label,
    field,
    binding: {
      source: "upstream",
      node_id: node.id,
      output: step.output,
      path: field.path,
    },
  }));
}

/** 沿真实连线读取上游节点和当前数据集的预览标注。 */
export function useBindingChoices(
  graph: Graph,
  nodeID: string,
  datasetIDs: string[],
) {
  const reachable = ancestors(graph, nodeID);
  const chain = graph.nodes
    .filter((n) => !n.kind && reachable.has(n.id))
    .map((n) => ({ ...n, name: n.name ? nodeLabel(graph, n.id) : n.name }));
  const address = JSON.stringify(
    chain.map(({ id, ref, name, steps }) => ({
      id,
      ref,
      name,
      steps: steps?.map(({ key, template }) => ({ key, template })),
    })),
  );
  const loadUpstream = useCallback(
    async (signal: AbortSignal) => {
      const refs = JSON.parse(address) as FlowNode[];
      const groups = await Promise.all(
        refs.map(async (source) => {
          const { ref } = source;
          if (!ref) {
            return [];
          }
          const node = await getNode(ref.node_id, ref.version, signal);
          if (!node.ready) return [];
          return outputChoices(source, node.spec, node.fields);
        }),
      );
      return groups.flat();
    },
    [address],
  );
  const annotationDataset = nodeID
    ? JSON.stringify(datasetIDs.filter(Boolean))
    : "";
  const loadAnnotations = useCallback(
    async (signal: AbortSignal) => {
      if (!annotationDataset) return { choices: [], cameras: [] };
      const selected = JSON.parse(annotationDataset) as string[];
      const pages = await Promise.all(
        [...new Set(selected)].map((id) => getDatasetPreview(id, 1, signal)),
      );
      const preview = { samples: pages.flatMap((page) => page.samples) };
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
        binding: { source: "annotation", annotation_id: item.id },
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
