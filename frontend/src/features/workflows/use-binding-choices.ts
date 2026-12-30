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
export function outputChoices(
  node: FlowNode,
  spec: NodeSpec,
  contracts: FieldContract[],
  before?: number,
) {
  return contracts.slice(0, before).flatMap((contract, index) => {
    const step = spec.steps[index];
    const selection = node.steps?.find((item) => item.key === step.key);
    const template = activeTemplate(contract.templates, selection);
    const prefix =
      before === undefined
        ? "上游 · " + (node.name ?? node.id) + " [" + node.id.slice(-6) + "]"
        : "此前步骤 · " + contract.operator_name;
    return (template?.outputs ?? []).map((field): Choice => ({
      label: prefix + " · " + step.output + field.path + " · " + field.label,
      field,
      binding: {
        source: before === undefined ? "upstream" : "previous",
        node_id: before === undefined ? node.id : undefined,
        step_key: before === undefined ? undefined : step.key,
        output: step.output,
        path: field.path,
      },
    }));
  });
}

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
          const node = await getNode(ref.node_id, ref.version, signal);
          if (!node.ready) return [];
          return outputChoices(source, node.spec, node.fields);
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
