/** 读取可选数据集及所选录制的有限预览，切换时同时清除下级选择。 */
"use client";

import { useCallback, useState } from "react";
import {
  getModelTestPreview,
  listModelTestSources,
  type ModelTestSelection,
} from "../../adapters/admin/model-tests";
import { listResultLocations } from "../../adapters/datasets/datasets";
import { useResource } from "../shared/use-resource";

/** 只允许使用当前预览中的 Episode 修订与相机。 */
export function useModelTestSource(initial?: Partial<ModelTestSelection>) {
  const [datasetId, setDatasetId] = useState(initial?.dataset_id ?? "");
  const [sampleId, setSampleId] = useState(initial?.sample_id ?? "");
  const [cameraKey, setCameraKey] = useState(initial?.camera_key ?? "");
  const [targetId, setTargetId] = useState(initial?.target_connection_id ?? "");
  const [restoredRevision, setRestoredRevision] = useState(
    initial?.input_revision,
  );
  const datasets = useResource(listModelTestSources);
  const locations = useResource(listResultLocations);
  const items = datasets.value?.items ?? [];
  const targets = locations.value?.items ?? [];
  const selected = items.some((item) => item.dataset_id === datasetId);
  const target = targets.some(
    (location) => location.connection_id === targetId,
  );
  const loadPreview = useCallback(
    (signal: AbortSignal) => {
      return selected
        ? getModelTestPreview(datasetId, signal)
        : Promise.resolve(undefined);
    },
    [datasetId, selected],
  );
  const preview = useResource(loadPreview);
  const matchingSample = preview.value?.samples.find(
    (entry) => entry.sample_id === sampleId,
  );
  const sampleChanged = Boolean(
    restoredRevision &&
    preview.value &&
    matchingSample?.input_revision !== restoredRevision,
  );
  const sample = sampleChanged ? undefined : matchingSample;
  const camera = sample?.episode.cameras?.find(
    (entry) => entry.camera_key === cameraKey,
  );

  /** 切换录制后重新选择样本和相机。 */
  function selectDataset(id: string) {
    setDatasetId(id);
    selectSample("");
  }

  /** 切换 Episode 后清除上一个样本的相机。 */
  function selectSample(id: string) {
    setSampleId(id);
    setCameraKey("");
    setRestoredRevision(undefined);
  }

  return {
    datasets,
    items,
    locations,
    targets,
    preview,
    datasetId: selected ? datasetId : "",
    sampleId: sample?.sample_id ?? "",
    cameraKey: camera?.camera_key ?? "",
    targetId: target ? targetId : "",
    sampleChanged,
    sample,
    camera,
    selectDataset,
    selectSample,
    selectCamera: setCameraKey,
    selectTarget: setTargetId,
    selection:
      selected && sample && camera && target
        ? {
            dataset_id: datasetId,
            sample_id: sample.sample_id,
            input_revision: sample.input_revision,
            camera_key: camera.camera_key,
            target_connection_id: targetId,
          }
        : undefined,
  };
}

/** 读取隔离结果的独立预览；关闭结果区时取消读取。 */
export function useModelTestPreview(datasetId: string) {
  const load = useCallback(
    (signal: AbortSignal) => getModelTestPreview(datasetId, signal),
    [datasetId],
  );
  return useResource(load);
}
