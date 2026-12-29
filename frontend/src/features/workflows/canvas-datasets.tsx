/** 数据集端点展示本次输入选择和已提交的结果，不直接访问接口。 */
import Link from "next/link";
import type { Dataset } from "../../adapters/datasets/datasets";
import type { Run } from "../../adapters/workflows/workflows";
import { ResourceFeedback } from "../../components/resource-feedback";
import { runStatusText } from "./run-status";

/** 选择可读取的数据集并提交当前画布。 */
export function InputDatasetSettings({
  datasets,
  datasetID,
  busy,
  action,
  onSelect,
  onNavigate,
  onRun,
}: {
  datasets: {
    value?: Dataset[];
    loading: boolean;
    error?: string;
    /** 重新读取共享数据集。 */
    retry: () => void;
  };
  datasetID: string;
  busy: boolean;
  action: string;
  /** 前往数据集页面前保护未保存的改动。 */
  onNavigate: (event: { preventDefault: () => void }) => void;
  /** 选择本次准备使用的输入。 */
  onSelect: (id: string) => void;
  /** 以选中的数据集运行当前画布。 */
  onRun: () => void;
}) {
  const entries = datasets.value ?? [];
  const available = entries.some((item) => item.dataset_id === datasetID);
  return (
    <>
      <ResourceFeedback {...datasets} />
      <form
        className="studio-dataset-form"
        onSubmit={(event) => {
          event.preventDefault();
          onRun();
        }}
      >
        <label>
          选择输入数据集
          <select
            value={available ? datasetID : ""}
            disabled={busy || !entries.length}
            onChange={(event) => onSelect(event.target.value)}
          >
            <option value="">请选择数据集</option>
            {entries.map((item) => (
              <option key={item.dataset_id} value={item.dataset_id}>
                {item.display_name || item.name}
                {item.is_result ? "（工作流结果）" : ""}
              </option>
            ))}
          </select>
        </label>
        {available && (
          <Link href={"/datasets/" + datasetID} onNavigate={onNavigate}>
            查看输入数据集
          </Link>
        )}
        {datasets.value && !entries.length && (
          <Link href="/datasets" onNavigate={onNavigate}>
            先绑定一个数据集
          </Link>
        )}
        <button type="submit" disabled={!available || busy || !!datasets.error}>
          {busy ? "正在提交…" : action}
        </button>
      </form>
    </>
  );
}

/** 显示当前回执及输出入口；失败时仅显示原因和运行记录。 */
export function OutputDatasetSettings({
  runID,
  receipt,
  onOpenHistory,
  onNavigate,
}: {
  runID: string;
  /** 前往数据集结果前保护未保存的改动。 */
  onNavigate: (event: { preventDefault: () => void }) => void;
  /** 在画布内打开记录，默认选中当前回执。 */
  onOpenHistory: () => void;
  receipt: {
    value?: Run;
    error?: string;
    loading: boolean;
    /** 再次读取原运行编号。 */
    retry: () => void;
  };
}) {
  const run = receipt.value;
  return (
    <>
      {runID ? (
        <ResourceFeedback {...receipt} />
      ) : (
        <p>运行成功后在这里查看结果数据集。</p>
      )}
      {run && (
        <p role="status">
          {runStatusText[run.status]}
          {run.code && " · " + run.code}
        </p>
      )}
      {run?.result_dataset_id && (
        <Link
          href={"/datasets/" + run.result_dataset_id}
          onNavigate={onNavigate}
        >
          查看结果数据集
        </Link>
      )}
      {run && run.mode !== "all" && (
        <p>本次只运行部分节点，结果保存在节点和运行记录中。</p>
      )}
      <button type="button" onClick={onOpenHistory}>
        {runID ? "查看本次运行详情" : "打开运行记录"}
      </button>
    </>
  );
}
