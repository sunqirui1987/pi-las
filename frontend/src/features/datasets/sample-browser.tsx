/** 复用数据集播放器，切换数据集时重置分页并释放媒体。 */
import { useSampleBrowser } from "./use-sample-browser";
import { ContainerPreview } from "./container-preview";
import { ResourceFeedback } from "../../components/resource-feedback";
import { EpisodeLibrary } from "./episode-library";
import { EpisodePreview } from "./episode-preview";
import "./result-review.css";

/** 数据集详情和画布按同一预览响应选择读取器，选中样本和时间均不写回图。 */
export function SampleBrowser({ id }: { id: string }) {
  const {
    preview: data,
    loading,
    error,
    retry,
    sample,
    query,
    setQuery,
    select,
    stepsOpen,
    closeSteps,
    changePage,
  } = useSampleBrowser(id);
  return (
    <section className="dataset-browser">
      <ResourceFeedback loading={loading} error={error} retry={retry} />
      {data?.containers && <ContainerPreview data={data} onPage={changePage} />}
      {data?.empty && <p>没有可预览的录制。</p>}
      {data && sample && (
        <div className="dataset-browser-layout">
          <EpisodeLibrary
            id={id}
            preview={data}
            selectedID={sample.sample_id}
            query={query}
            onQuery={setQuery}
            onSelect={select}
            onPage={changePage}
          />
          <EpisodePreview
            stepsOpen={stepsOpen}
            closeSteps={closeSteps}
            id={id}
            key={sample.sample_id + ":" + sample.input_revision}
            sample={sample}
            onRefresh={retry}
          />
        </div>
      )}
    </section>
  );
}
