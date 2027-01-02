/** 装配录制目录与当前样本，分页和筛选不会改变数据集登记。 */
import Link from "next/link";
import { Download, Film, ArrowRight, Info, Save } from "lucide-react";
import { useState } from "react";
import { PageHeading } from "../../components/page-heading";
import { Modal } from "../../components/modal";
import {
  recordingDuration,
  recordingTime,
} from "../../components/recording-time";
import { formatLabel, sourceLabel, statusLabel } from "./dataset-metadata";
import {
  datasetDownloadURL,
  type Dataset,
} from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { useSampleBrowser } from "./use-sample-browser";
import { EpisodeLibrary } from "./episode-library";
import { EpisodePreview } from "./episode-preview";
import { useResultReview } from "./use-result-review";
import "./dataset-preview.css";
import "./result-review.css";

/** 托管录制不暴露内部对象路径，云端目录仅使用登记返回的位置。 */
function storageLabel(item: Dataset) {
  if (item.result_directory) {
    return item.result_directory;
  }
  if (item.source === "CAPTURE") {
    return "网关托管 · LeRobot";
  }
  if (item.location) {
    return item.location.bucket + " / " + item.location.prefix;
  }
  return item.is_result ? "多来源结果 · LeRobot" : "尚未绑定存储目录";
}

/** 在存储信息下展示样本库和录制回放，独立反馈录制索引错误。 */
export function DatasetBrowser({
  id,
  item,
  onRefresh,
}: {
  id: string;
  item: Dataset;
  /** 更新存储位置及结果登记状态。 */
  onRefresh: () => void;
}) {
  const result = !!item.is_result;
  const datasetName = item.display_name || item.name;
  const capture = item.source === "CAPTURE" && !result;
  const [dialog, setDialog] = useState<"storage" | "save" | "export">();
  const [editing, setEditing] = useState(false);
  const {
    preview,
    reload,
    loading,
    error,
    retry,
    sample,
    query,
    setQuery,
    select,
    changePage,
    jump,
    setJump,
    initialTime,
  } = useSampleBrowser(id);
  const review = useResultReview(
    id,
    result,
    preview?.result_revision,
    (episode, time) => {
      setEditing(false);
      setDialog(undefined);
      reload(episode, time);
      onRefresh();
    },
    editing,
    dialog === "export",
  );
  /** 未完成的片段独立于已确认草稿，切换前仅询问本次修改。 */
  function leaveEpisode() {
    if (review.draft.busy) {
      return false;
    }
    if (
      editing &&
      !window.confirm("当前时间轴还没有保存到七牛云，放弃本次编辑并切换示范？")
    ) {
      return false;
    }
    setEditing(false);
    return true;
  }
  const quality = review.quality.value;
  const singleCapture = capture && preview?.total === 1;

  return (
    <section
      className="dataset-browser"
      aria-label="数据集预览"
      aria-busy={loading}
    >
      <div className="dataset-top">
        <PageHeading
          title={datasetName}
          back={{ href: "/datasets", label: "返回数据集" }}
          action={
            <>
              {capture && !editing && (
                <a
                  href={datasetDownloadURL(id)}
                  download
                  className="icon-button recording-download"
                >
                  <Download size={16} aria-hidden />
                  下载 LeRobot
                </a>
              )}
              {!editing && review.count === 0 && (
                <Link
                  className="primary icon-button"
                  href={"/training-api?dataset=" + encodeURIComponent(id)}
                >
                  发布训练 <ArrowRight size={16} aria-hidden />
                </Link>
              )}
              {!editing && review.count > 0 && (
                <button
                  className="primary"
                  type="button"
                  onClick={() => setDialog("save")}
                >
                  <Save size={16} aria-hidden />
                  保存到当前数据集
                </button>
              )}
            </>
          }
        />
        <div className="dataset-summary">
          {review.confirmed && !editing && (
            <span role="status">已保存到七牛云</span>
          )}
          {review.count > 0 && (
            <span className="draft-indicator">
              草稿 · {review.count} 项未保存
            </span>
          )}
          <span className="dataset-ready">{statusLabel(item)}</span>
          <span>{result ? "云端结果" : sourceLabel(item.source)}</span>
          <span>{formatLabel(item.format)}</span>
          {item.device && <span>{item.device}</span>}
          {item.recorded_at && <span>{recordingTime(item.recorded_at)}</span>}
          {quality && (
            <>
              <span className="dataset-coverage">
                附加标注 {quality.annotated} / {quality.total}
              </span>
              <span>{quality.actions} 段动作</span>
              {quality.inspect.length > 0 ? (
                <select
                  aria-label="定位待复核示范"
                  value={jump ?? ""}
                  disabled={!preview}
                  onChange={(event) => {
                    if (!preview || !event.target.value || !leaveEpisode()) {
                      return;
                    }
                    const index = Number(event.target.value);
                    changePage(Math.floor(index / preview.page_size) + 1);
                    setJump(index);
                  }}
                >
                  <option value="">待复核 · {quality.inspect.length} 条</option>
                  {quality.inspect.map((index) => (
                    <option key={index} value={index}>
                      Episode {index}
                    </option>
                  ))}
                </select>
              ) : (
                <span>待复核 0</span>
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
            <dd>{result ? "云端结果" : sourceLabel(item.source)}</dd>
            <dt>格式</dt>
            <dd>
              {item.conversion &&
                formatLabel(item.conversion.input_format) + " → "}
              {formatLabel(item.format)}
            </dd>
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
          {result && (
            <p className="muted">
              七牛云保存完整标注和每条示范的录制修订。视频与轨迹沿用原文件。需要独立的
              LeRobot 目录时可另行导出。
            </p>
          )}
          {sample && !editing && !review.count && (
            <button type="button" onClick={() => setDialog("export")}>
              导出 LeRobot 文件
            </button>
          )}
        </Modal>
      )}
      {dialog === "export" && (
        <Modal
          title="导出 LeRobot 文件"
          description="独立交付会在 output/workflow/exports/ 另存视频、轨迹和标注，占用额外空间。只需训练时，直接发布即可复用原视频。"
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
      {dialog === "save" && review.count > 0 && (
        <Modal
          title="保存到当前数据集"
          description={
            "待保存 " + review.count + " 项修改，已发布的训练版本保持不变。"
          }
          busy={review.draft.busy}
          onClose={() => setDialog(undefined)}
          footer={
            <button
              className="primary"
              type="button"
              disabled={review.draft.busy || !preview}
              onClick={() => void review.save()}
            >
              {review.draft.busy ? "正在保存…" : "确认保存"}
            </button>
          }
        >
          {review.error && <Feedback kind="error">{review.error}</Feedback>}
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
              onSelect={(next) => {
                if (next !== sample.sample_id && leaveEpisode()) {
                  select(next);
                }
              }}
              onPage={(page) => {
                if (leaveEpisode()) {
                  changePage(page);
                }
              }}
            />
          )}
          <EpisodePreview
            datasetName={datasetName}
            initialTime={initialTime}
            onEditing={setEditing}
            draft={review.draft}
            result={result}
            key={JSON.stringify([sample.sample_id, sample.input_revision])}
            id={id}
            sample={sample}
            onRefresh={() => {
              if (leaveEpisode()) {
                retry();
              }
            }}
          />
        </div>
      )}
    </section>
  );
}
