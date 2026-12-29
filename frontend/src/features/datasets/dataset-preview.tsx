/** 装配录制目录与当前样本，分页和筛选不会改变数据集登记。 */
import { Film } from "lucide-react";
import { useCallback, useState } from "react";
import { getDatasetPreview } from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { useResource } from "../shared/use-resource";
import { EpisodeLibrary } from "./episode-library";
import { EpisodePreview } from "./episode-preview";
import { useResultReview } from "./use-result-review";
import "./dataset-preview.css";
import "./result-review.css";

/** 在存储信息下展示样本库和录制回放，独立反馈录制索引错误。 */
export function DatasetBrowser({
  id,
  result,
}: {
  id: string;
  result: boolean;
}) {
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
      className="card dataset-browser"
      aria-label="数据集预览"
      aria-busy={loading}
    >
      <header className="dataset-browser-heading">
        <h2>
          <Film aria-hidden size={19} /> 数据集预览
        </h2>
        {preview && <span className="pill">{preview.total} 条 Episode</span>}
      </header>
      {result && (
        <section className="review-panel" aria-label="结果复核与交付">
          <div className="review-row">
            {quality && (
              <>
                <strong>
                  标注覆盖 {quality.annotated} / {quality.total}
                </strong>
                <span>{quality.actions} 段动作</span>
                <select
                  aria-label="定位空输出"
                  value={jump ?? ""}
                  disabled={!quality.inspect.length || !preview}
                  onChange={(e) => {
                    if (!preview || !e.target.value) return;
                    const n = Number(e.target.value);
                    changePage(Math.floor(n / preview.page_size) + 1);
                    setJump(n);
                  }}
                >
                  <option value="">空输出 · {quality.inspect.length} 条</option>
                  {quality.inspect.map((i) => (
                    <option value={i} key={i}>
                      Episode {i}
                    </option>
                  ))}
                </select>
              </>
            )}
            {review.quality.error && (
              <button type="button" onClick={review.quality.retry}>
                重试读取覆盖情况
              </button>
            )}
          </div>
          {review.count > 0 ? (
            <div className="review-row">
              <span>待保存 {review.count} 项</span>
              <input
                aria-label="校对版本名称"
                maxLength={120}
                value={review.name}
                onChange={(e) => review.setName(e.target.value)}
              />
              <button
                type="button"
                className="primary"
                disabled={review.draft.busy || !review.name.trim()}
                onClick={() => void review.save()}
              >
                保存为新数据集
              </button>
            </div>
          ) : (
            <div className="review-row">
              <select
                aria-label="七牛结果存储"
                value={review.chosen}
                disabled={review.draft.busy || !review.chosen}
                onChange={(e) => review.choose(e.target.value)}
              >
                {!review.chosen && (
                  <option value="">
                    {review.targets.loading
                      ? "正在加载结果存储"
                      : "请先配置结果存储"}
                  </option>
                )}
                {review.targets.value?.items.map((root) => (
                  <option value={root.connection_id} key={root.connection_id}>
                    {root.bucket} / {root.prefix}
                  </option>
                ))}
              </select>
              <button
                type="button"
                className="primary"
                disabled={review.draft.busy || !review.chosen}
                onClick={() => void review.publish()}
              >
                {review.draft.busy ? "正在写入并核验…" : "导出到七牛云"}
              </button>
              {review.targets.error && (
                <button type="button" onClick={review.targets.retry}>
                  重试读取存储
                </button>
              )}
            </div>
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
        </section>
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
        <div className="dataset-browser-layout">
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
