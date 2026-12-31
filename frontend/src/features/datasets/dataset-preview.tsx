/** 装配录制目录与当前样本，分页和筛选不会改变数据集登记。 */
import { Download, Film, CloudUpload, Info, Save } from "lucide-react";
import { useCallback, useState } from "react";
import { PageHeading } from "../../components/page-heading";
import { Modal } from "../../components/modal";
import {
  recordingDuration,
  recordingTime,
} from "../../components/recording-time";
import { formatLabel, sourceLabel, statusLabel } from "./dataset-metadata";
import {
  getDatasetPreview,
  datasetDownloadURL,
  type Dataset,
} from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { useResource } from "../shared/use-resource";
import { EpisodeLibrary } from "./episode-library";
import { EpisodePreview } from "./episode-preview";
import { useResultReview } from "./use-result-review";
import "./dataset-preview.css";
import "./result-review.css";

/** 托管录制不暴露内部对象路径，云端目录仅使用登记返回的位置。 */
function storageLabel(item: Dataset) {
  if (item.source === "CAPTURE" && !item.is_result) {
    return "网关托管 · LeRobot";
  }
  if (item.location) {
    return item.location.bucket + " / " + item.location.prefix;
  }
  return item.is_result ? "多来源结果 · 分来源导出" : "尚未绑定存储目录";
}

/** 在存储信息下展示样本库和录制回放，独立反馈录制索引错误。 */
export function DatasetBrowser({ id, item }: { id: string; item: Dataset }) {
  const result = !!item.is_result;
  const capture = item.source === "CAPTURE" && !result;
  const [dialog, setDialog] = useState<"storage" | "save" | "export">();
  const review = useResultReview(id, result);
  const quality = review.quality.value;
  const [jump, setJump] = useState<number>();
  const [page, setPage] = useState(1);
  const [sampleID, setSampleID] = useState<string>();
  const [query, setQuery] = useState("");
  const load = useCallback(
    (signal: AbortSignal) => getDatasetPreview(id, page, signal),
    [id, page],
  );
  const { value: preview, loading, error, retry } = useResource(load);
  const singleCapture = capture && preview?.total === 1;
  const sample =
    preview?.samples.find((item) => item.episode.episode_index === jump) ??
    preview?.samples.find((item) => item.sample_id === sampleID) ??
    preview?.samples[0];

  /** 翻页清除本页筛选，默认打开新页的第一条录制。 */
  function changePage(next: number) {
    setQuery("");
    setSampleID(undefined);
    setJump(undefined);
    setPage(next);
  }

  return (
    <section
      className="dataset-browser"
      aria-label="数据集预览"
      aria-busy={loading}
    >
      <div className="dataset-top">
        <PageHeading
          title={item.display_name || item.name}
          back={{ href: "/datasets", label: "返回数据集" }}
          action={
            <>
              {capture && (
                <a
                  href={datasetDownloadURL(id)}
                  download
                  className="primary icon-button recording-download"
                >
                  <Download size={16} aria-hidden />
                  下载 LeRobot
                </a>
              )}
              {result &&
                (review.count > 0 ? (
                  <button
                    className="primary"
                    type="button"
                    onClick={() => setDialog("save")}
                  >
                    <Save size={16} />
                    保存修改 · {review.count}
                  </button>
                ) : (
                  <button
                    type="button"
                    className="primary"
                    onClick={() => setDialog("export")}
                  >
                    <CloudUpload size={16} />
                    导出到七牛云
                  </button>
                ))}
            </>
          }
        />
        <div className="dataset-summary">
          <span className="dataset-ready">{statusLabel(item)}</span>
          <span>{result ? "工作流结果" : sourceLabel(item.source)}</span>
          <span>{formatLabel(item.format)}</span>
          {item.device && <span>{item.device}</span>}
          {item.recorded_at && <span>{recordingTime(item.recorded_at)}</span>}
          {quality && (
            <>
              <span className="dataset-coverage">
                标注覆盖 {quality.annotated} / {quality.total}
              </span>
              <span>{quality.actions} 段动作</span>
              {quality.inspect.length > 0 ? (
                <select
                  aria-label="定位空输出"
                  value={jump ?? ""}
                  disabled={!preview}
                  onChange={(event) => {
                    if (!preview || !event.target.value) {
                      return;
                    }
                    const index = Number(event.target.value);
                    changePage(Math.floor(index / preview.page_size) + 1);
                    setJump(index);
                  }}
                >
                  <option value="">空输出 · {quality.inspect.length} 条</option>
                  {quality.inspect.map((index) => (
                    <option key={index} value={index}>
                      Episode {index}
                    </option>
                  ))}
                </select>
              ) : (
                <span>空输出 0</span>
              )}
            </>
          )}
          {review.quality.error && (
            <button type="button" onClick={review.quality.retry}>
              重试读取覆盖情况
            </button>
          )}
          <button type="button" onClick={() => setDialog("storage")}>
            存储与读取 <Info size={13} />
          </button>
        </div>
      </div>
      {dialog === "storage" && (
        <Modal title="存储与读取" onClose={() => setDialog(undefined)}>
          <dl className="dataset-storage">
            <dt>数据集 ID</dt>
            <dd>
              <code>{item.dataset_id}</code>
            </dd>
            {item.display_name && item.name !== item.dataset_id && (
              <>
                <dt>原始名称</dt>
                <dd>{item.name}</dd>
              </>
            )}
            <dt>来源</dt>
            <dd>{result ? "工作流结果" : sourceLabel(item.source)}</dd>
            <dt>格式</dt>
            <dd>{formatLabel(item.format)}</dd>
            <dt>采集设备</dt>
            <dd>{item.device || "未提供"}</dd>
            <dt>录制时间</dt>
            <dd>{recordingTime(item.recorded_at)}</dd>
            {capture && item.duration_ns !== undefined && (
              <>
                <dt>采集耗时</dt>
                <dd>{recordingDuration(item.duration_ns)}</dd>
              </>
            )}
            <dt>存储目录</dt>
            <dd>{storageLabel(item)}</dd>
          </dl>
        </Modal>
      )}
      {dialog === "save" && review.count > 0 && (
        <Modal
          title="保存为新数据集"
          description={"待保存 " + review.count + " 项修改，原数据集保持不变。"}
          busy={review.draft.busy}
          onClose={() => setDialog(undefined)}
          footer={
            <button
              className="primary"
              type="button"
              disabled={review.draft.busy || !review.name.trim()}
              onClick={() => void review.save()}
            >
              {review.draft.busy ? "正在保存…" : "保存为新数据集"}
            </button>
          }
        >
          <label>
            校对版本名称
            <input
              data-initial-focus
              aria-label="校对版本名称"
              maxLength={120}
              value={review.name}
              disabled={review.draft.busy}
              onChange={(event) => review.setName(event.target.value)}
            />
          </label>
          {review.error && <Feedback kind="error">{review.error}</Feedback>}
        </Modal>
      )}
      {dialog === "export" && (
        <Modal
          title="导出到七牛云"
          description="选择目标目录，导出当前已保存的版本。"
          busy={review.draft.busy}
          onClose={() => setDialog(undefined)}
          footer={
            <button
              className="primary"
              type="button"
              disabled={review.draft.busy || !review.chosen}
              onClick={() => void review.publish()}
            >
              {review.draft.busy ? "正在写入并核验…" : "确认导出"}
            </button>
          }
        >
          <label className="dataset-target">
            目标目录
            <select
              aria-label="七牛结果存储"
              disabled={review.draft.busy || !review.chosen}
              value={review.chosen}
              onChange={(event) => review.choose(event.target.value)}
            >
              {!review.chosen && (
                <option value="">
                  {review.targets.loading
                    ? "正在加载结果存储"
                    : "请先配置结果存储"}
                </option>
              )}
              {review.targets.value?.items.map((root) => (
                <option key={root.connection_id} value={root.connection_id}>
                  {root.bucket} / {root.prefix}
                </option>
              ))}
            </select>
          </label>
          {review.targets.error && (
            <Feedback
              kind="error"
              action={
                <button type="button" onClick={review.targets.retry}>
                  重试读取存储
                </button>
              }
            >
              {review.targets.error}
            </Feedback>
          )}
          {review.error && <Feedback kind="error">{review.error}</Feedback>}
          {review.saved && (
            <p role="status">
              已核验 {review.saved.files} 个文件，复用 {review.saved.reused} 个
              ·{" "}
              <code>
                {review.saved.bucket}/{review.saved.prefix}
              </code>
            </p>
          )}
        </Modal>
      )}
      {loading && <Feedback kind="loading">正在读取样本库…</Feedback>}
      {error && (
        <Feedback
          kind="error"
          action={
            <button type="button" onClick={retry}>
              重新读取列表
            </button>
          }
        >
          {error}
        </Feedback>
      )}
      {preview?.empty && (
        <EmptyState icon={Film} title="此数据集没有录制 Episode" />
      )}
      {preview && sample && (
        <div
          className={
            singleCapture ? "dataset-single-capture" : "dataset-browser-layout"
          }
        >
          {!singleCapture && (
            <EpisodeLibrary
              preview={preview}
              selectedID={sample.sample_id}
              query={query}
              onQuery={setQuery}
              onSelect={(value) => {
                setJump(undefined);
                setSampleID(value);
              }}
              onPage={changePage}
            />
          )}
          <EpisodePreview
            draft={result ? review.draft : undefined}
            key={JSON.stringify([sample.sample_id, sample.input_revision])}
            id={id}
            sample={sample}
            onRefresh={retry}
          />
        </div>
      )}
    </section>
  );
}
