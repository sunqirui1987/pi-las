/** 装配录制目录与当前样本，分页和筛选不会改变数据集登记。 */
import { Film } from "lucide-react";
import { useCallback, useState } from "react";
import { getDatasetPreview } from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { useResource } from "../shared/use-resource";
import { EpisodeLibrary } from "./episode-library";
import { EpisodePreview } from "./episode-preview";
import "./dataset-preview.css";

/** 在存储信息下展示样本库和录制回放，独立反馈录制索引错误。 */
export function DatasetBrowser({ id }: { id: string }) {
  const [page, setPage] = useState(1);
  const [sampleID, setSampleID] = useState<string>();
  const [query, setQuery] = useState("");
  const load = useCallback(
    (signal: AbortSignal) => getDatasetPreview(id, page, signal),
    [id, page],
  );
  const { value: preview, loading, error, retry } = useResource(load);
  const sample =
    preview?.samples.find((item) => item.sample_id === sampleID) ??
    preview?.samples[0];

  /** 翻页清除本页筛选，默认打开新页的第一条录制。 */
  function changePage(next: number) {
    setQuery("");
    setSampleID(undefined);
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
            onSelect={setSampleID}
            onPage={changePage}
          />
          <EpisodePreview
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
