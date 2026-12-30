/** 复用数据集播放器，切换数据集时重置分页并释放媒体。 */
import { useCallback, useState } from "react";
import { getDatasetPreview } from "../../adapters/datasets/datasets";
import { Modal } from "../../components/modal";
import { ResourceFeedback } from "../../components/resource-feedback";
import { EpisodeLibrary } from "../datasets/episode-library";
import { EpisodePreview } from "../datasets/episode-preview";
import { useResource } from "../shared/use-resource";

/** 数据集读取只在用户打开预览时发生，选中样本和时间均不写回图。 */
function SampleBrowser({ id }: { id: string }) {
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
      {data?.empty && <p>没有可预览的录制。</p>}
      {data && sample && (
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

/** 打开时只请求所选来源的预览。切换来源替换一根连线，不触发运行。 */
export function DatasetPreview({
  source,
  inputID,
  additional,
  outputID,
  historical,
  onSource,
  onClose,
}: {
  source?: string;
  inputID: string;
  additional: { id: string; label: string; dataset?: string }[];
  outputID?: string;
  historical: boolean;
  /** 将预览连接到输入或输出端点。 */
  onSource: (id: string) => void;
  /** 关闭预览并释放播放器。 */
  onClose: () => void;
}) {
  const id =
    source === "output"
      ? outputID
      : source === "input"
        ? inputID
        : additional.find((n) => n.id === source)?.dataset;
  return (
    <Modal
      wide
      title="数据集预览"
      onClose={onClose}
      headerAction={
        <select
          aria-label="预览来源"
          value={source ?? ""}
          onChange={(event) => onSource(event.target.value)}
        >
          {!source && (
            <option disabled value="">
              请选择数据集
            </option>
          )}
          <option value="input">输入数据集</option>
          {additional.map((node) => (
            <option key={node.id} value={node.id}>
              {node.label}
            </option>
          ))}
          <option value="output">
            {historical ? "输出数据集（历史运行）" : "输出数据集"}
          </option>
        </select>
      }
    >
      {!source && <p>请选择要预览的数据集。</p>}
      {source && !id && (
        <p>
          {source === "output"
            ? "本次运行还没有可预览的输出。"
            : "请先在输入数据集节点选择数据集。"}
        </p>
      )}
      {source && id && <SampleBrowser key={id} id={id} />}
    </Modal>
  );
}
