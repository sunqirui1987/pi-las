/** 复用数据集播放器，切换数据集时重置分页并释放媒体。 */
import { useCallback, useState } from "react";
import { getDatasetPreview } from "../../adapters/datasets/datasets";
import { RecordingPlayer } from "./recording-player";
import { ContainerPreview } from "./container-preview";
import { ResourceFeedback } from "../../components/resource-feedback";
import { EpisodeLibrary } from "./episode-library";
import { EpisodePreview } from "./episode-preview";
import { useResource } from "../shared/use-resource";

/** 数据集详情和画布按同一预览响应选择读取器，选中样本和时间均不写回图。 */
export function SampleBrowser({ id }: { id: string }) {
  const [page, setPage] = useState(1);
  const [query, setQuery] = useState("");
  const [current, select] = useState("");
  const load = useCallback(
    (signal: AbortSignal) => getDatasetPreview(id, page, signal),
    [id, page],
  );
  const resource = useResource(load);
  const data = resource.value;
  const sample =
    data?.samples.find((s) => s.sample_id === current) ?? data?.samples[0];
  return (
    <section className="dataset-browser">
      <ResourceFeedback {...resource} />
      {data?.recording && <RecordingPlayer id={id} index={data.recording} />}
      {data?.containers && <ContainerPreview data={data} onPage={setPage} />}
      {data?.empty && <p>没有可预览的录制。</p>}
      {data && !data.recording && sample && (
        <div className="dataset-browser-layout">
          <EpisodeLibrary
            preview={data}
            selectedID={sample.sample_id}
            query={query}
            onQuery={setQuery}
            onSelect={select}
            onPage={(next) => {
              setPage(next);
              setQuery("");
              select("");
            }}
          />
          <EpisodePreview
            id={id}
            key={sample.sample_id + ":" + sample.input_revision}
            sample={sample}
            onRefresh={resource.retry}
          />
        </div>
      )}
    </section>
  );
}
