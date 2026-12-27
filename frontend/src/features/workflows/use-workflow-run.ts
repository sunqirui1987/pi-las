"use client";

/** 管理正式运行的数据集选择、幂等提交与状态查询。 */
import { useEffect, useRef, useState } from "react";
import {
  isReadableDataset,
  listDatasets,
  listResultLocations,
  type DatasetLocation,
  type Dataset,
} from "../../adapters/datasets/datasets";
import { listOperators } from "../../adapters/operators/catalog";
import { readVersion } from "../../adapters/workflows/drafts";
import {
  startRun,
  type RunInput,
  type WorkflowRun,
} from "../../adapters/workflows/runs";
import { runIsActive, useRunStatus } from "./use-run-status";

/** 打开面板时读取源和目标，提交未知时保留同一幂等键供用户重试。 */
export function useWorkflowRun(workflow: string, open: boolean) {
  const [datasets, setDatasets] = useState<Dataset[]>([]);
  const [targets, setTargets] = useState<DatasetLocation[]>([]);
  const [loading, setLoading] = useState(true);
  const [datasetError, setDatasetError] = useState("");
  const [datasetRetry, setDatasetRetry] = useState(0);
  const [accepted, setAccepted] = useState<WorkflowRun>();
  const [sending, setSending] = useState(false);
  const [submitError, setSubmitError] = useState("");
  const pending = useRef(false);
  const previous = useRef<{ input: RunInput; key: string }>(undefined);
  const status = useRunStatus(workflow, accepted?.run_id);
  const run = status.run ?? accepted;
  const active = runIsActive(run?.status);

  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    setLoading(true);
    setDatasetError("");
    Promise.all([
      listDatasets("", controller.signal),
      listResultLocations(controller.signal),
    ])
      .then(([recordings, locations]) => {
        if (controller.signal.aborted) return;
        setDatasets(recordings.items);
        setTargets(locations.items);
      })
      .catch((error: Error) => {
        if (!controller.signal.aborted) setDatasetError(error.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [open, datasetRetry]);

  /** 完全相同的未知提交才可复用幂等键。 */
  async function submit(input: RunInput) {
    if (active || pending.current) return false;
    pending.current = true;
    const prior = previous.current;
    const sameInput =
      prior?.input.workflow_version === input.workflow_version &&
      prior.input.dataset_id === input.dataset_id &&
      prior.input.result_connection_id === input.result_connection_id &&
      prior.input.confirm_external === input.confirm_external;
    const key = sameInput ? prior.key : crypto.randomUUID();
    previous.current = { input, key };
    setSending(true);
    setSubmitError("");
    try {
      setAccepted(await startRun(workflow, input, key));
      previous.current = undefined;
      return true;
    } catch (error) {
      setSubmitError(error instanceof Error ? error.message : "无法提交运行。");
      return false;
    } finally {
      pending.current = false;
      setSending(false);
    }
  }

  return {
    sources: datasets.filter(isReadableDataset),
    targets,
    loading,
    datasetError,
    run,
    active,
    sending,
    submitError,
    pollError: status.error,
    submit,
    reloadDatasets: () => setDatasetRetry((value) => value + 1),
    refresh: status.refresh,
  };
}

/** 按所选已保存版本解析实际外发范围，不从当前草稿推断。 */
export function useWorkflowDisclosure(workflow: string, version?: number) {
  const [retry, setRetry] = useState(0);
  const [result, setResult] = useState<{
    version?: number;
    notices?: string[];
    error?: string;
    retry: number;
  }>();
  useEffect(() => {
    if (!version) return;
    const controller = new AbortController();
    Promise.all([
      readVersion(workflow, version, controller.signal),
      listOperators("canvas", controller.signal),
    ])
      .then(([saved, catalog]) => {
        const notices = new Set<string>();
        for (const node of saved.graph.nodes) {
          const item = catalog.find(
            (entry) =>
              entry.operator_id === node.operator_id &&
              entry.version === node.version,
          );
          if (!item) throw new Error("已保存版本引用的节点不可用。");
          if (item.external_data)
            notices.add(item.name + "：" + item.external_data);
        }
        if (!controller.signal.aborted)
          setResult({ version, notices: [...notices], retry });
      })
      .catch((error: Error) => {
        if (!controller.signal.aborted)
          setResult({ version, error: error.message, retry });
      });
    return () => controller.abort();
  }, [workflow, version, retry]);
  const current =
    result?.version === version && result?.retry === retry ? result : undefined;
  return {
    notices: current?.notices,
    error: current?.error,
    refresh: () => setRetry((value) => value + 1),
  };
}
