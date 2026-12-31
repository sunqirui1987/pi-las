/** 数据集端点展示本次输入选择和已提交的结果，不直接访问接口。 */
import { workflowFailure } from "../../adapters/workflows/failure";
import Link from "next/link";
import { ArrowUpRight, History, Play } from "lucide-react";
import type { Dataset } from "../../adapters/datasets/datasets";
import type { Run } from "../../adapters/workflows/workflows";
import { ResourceFeedback } from "../../components/resource-feedback";
import { formatLabel } from "../datasets/dataset-metadata";
import { runStatusText } from "./run-status";

/** 选择可读取的数据集并提交当前画布。 */
export function InputDatasetSettings({
  datasets,
  parallelism,
  onParallelism,
  episodes,
  datasetID,
  busy,
  action,
  onSelect,
  onNavigate,
  onRun,
}: {
  datasets: {
    value?: Dataset[];
    query: string;
    page: number;
    more: boolean;
    pending: boolean;
    /** 按名称筛选候选项。 */
    search: (text: string) => void;
    /** 请求下一页。 */
    next: () => void;
    /** 回到上一页。 */
    previous: () => void;
    loading: boolean;
    error?: string;
    /** 重新读取共享数据集。 */
    retry: () => void;
  };
  parallelism: number;
  /** 调整不同 Episode 的执行并发，不改变同条算子顺序。 */
  onParallelism: (count: number) => void;
  episodes?: number[];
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
  const selected = entries.find((item) => item.dataset_id === datasetID);
  const available = Boolean(selected);
  return (
    <>
      <ResourceFeedback {...datasets} />
      {datasets.pending && !datasets.error && (
        <small role="status">有录制正在转换，就绪后自动刷新。</small>
      )}
      <input
        aria-label="搜索输入数据集"
        placeholder="搜索输入数据集"
        value={datasets.query}
        onChange={(event) => datasets.search(event.target.value)}
      />
      {(datasets.more || datasets.page > 1) && (
        <div>
          <button
            type="button"
            disabled={datasets.page === 1}
            onClick={datasets.previous}
          >
            上一页
          </button>
          <button
            type="button"
            disabled={!datasets.more}
            onClick={datasets.next}
          >
            下一页
          </button>
        </div>
      )}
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
                {item.format && " · " + formatLabel(item.format)}
                {item.is_result ? "（工作流结果）" : ""}
              </option>
            ))}
          </select>
        </label>
        <label>
          同时处理的 Episode
          <select
            value={parallelism}
            disabled={busy}
            onChange={(event) => onParallelism(Number(event.target.value))}
          >
            {[1, 2, 3, 4].map((n) => (
              <option key={n} value={n}>
                {n} 条{n === 1 ? " · 逐条执行" : ""}
              </option>
            ))}
          </select>
        </label>
        <small>
          视频标注每 8 秒左右分段调用，按原时间轴合并。并发仅影响不同 Episode。
        </small>
        {!!episodes?.length && (
          <details className="studio-input-episodes">
            <summary>本次输入 · {episodes.length} 条 Episode</summary>
            <ul>
              {episodes.map((id) => (
                <li key={id}>Episode {id}</li>
              ))}
            </ul>
          </details>
        )}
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
        <button
          className="studio-primary-action"
          type="submit"
          disabled={!available || busy || !!datasets.error}
        >
          <Play size={14} aria-hidden /> {action}
        </button>
      </form>
    </>
  );
}

/** 区分本次发布状态和历史回执；局部运行只提供运行记录入口。 */
export function OutputDatasetSettings({
  runID,
  receipt,
  historical,
  busy,
  onRun,
  onOpenHistory,
  onNavigate,
}: {
  runID: string;
  historical: boolean;
  busy: boolean;
  /** 执行整条工作流并在成功后发布结果。 */
  onRun: () => void;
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
  const fullRun = run?.mode === "all" ? run : undefined;
  const receiptAction = historical ? "查看历史运行详情" : "查看本次运行详情";
  return (
    <>
      <div className="studio-inspector-actions">
        <button
          className="studio-primary-action"
          type="button"
          disabled={busy}
          onClick={onRun}
        >
          <Play size={14} aria-hidden /> 运行并发布
        </button>
        <button type="button" onClick={onOpenHistory}>
          <History size={14} aria-hidden />{" "}
          {runID ? receiptAction : "打开运行记录"}
        </button>
      </div>
      {runID ? (
        <ResourceFeedback {...receipt} />
      ) : (
        <p>运行成功后在这里查看结果数据集。</p>
      )}
      {fullRun && (
        <p role="status">
          {historical && "历史 · "}
          {runStatusText[fullRun.status]}
          {fullRun.code && " · " + workflowFailure(fullRun.code)}
        </p>
      )}
      {fullRun?.status === "COMPLETED" && fullRun.result_dataset_id && (
        <Link
          href={"/datasets/" + fullRun.result_dataset_id}
          onNavigate={onNavigate}
        >
          {historical ? "查看历史结果数据集" : "查看结果数据集"}
          <ArrowUpRight size={14} aria-hidden />
        </Link>
      )}
      {fullRun?.result_dataset_deleted && <p>结果数据集已删除。</p>}
      {run && run.mode !== "all" && (
        <p>该记录只运行了部分节点，结果保存在节点和运行记录中。</p>
      )}
    </>
  );
}
