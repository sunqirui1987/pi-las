/** 样本库只筛选已读取的本页，选中样本由外层持有。 */
import { ChevronLeft, ChevronRight, ListVideo } from "lucide-react";
import type { DatasetPreview } from "../../adapters/datasets/datasets";
import { SearchField } from "../../components/collection-panel";
import { clock } from "./episode-time";

/** 样本库只发出选择、搜索和翻页意图。 */
type EpisodeLibraryProps = {
  preview: DatasetPreview;
  selectedID: string;
  query: string;
  /** 筛选当前页的 Episode 编号、样本 ID 或任务。 */
  onQuery: (query: string) => void;
  /** 打开该样本的录制。 */
  onSelect: (id: string, steps?: boolean) => void;
  /** 请求指定页的录制。 */
  onPage: (page: number) => void;
};

/** 显示录制时长、机位数和步骤数，搜索时保留正在查看的样本。 */
export function EpisodeLibrary({
  preview,
  selectedID,
  query,
  onQuery,
  onSelect,
  onPage,
}: EpisodeLibraryProps) {
  const keyword = query.trim().toLowerCase();
  const samples = preview.samples.filter(({ episode, sample_id }) =>
    [
      "Episode " + episode.episode_index,
      sample_id,
      ...(episode.tasks ?? []),
    ].some((value) => value.toLowerCase().includes(keyword)),
  );
  const pageCount = Math.max(1, Math.ceil(preview.total / preview.page_size));
  return (
    <nav className="dataset-episodes" aria-label="样本库">
      <div className="dataset-library-heading">
        <h3>
          <ListVideo size={16} aria-hidden /> 样本库{" "}
          <span className="pill">{preview.total}</span>
        </h3>
        <SearchField
          label="搜索本页样本"
          placeholder="本页编号 / 任务"
          value={query}
          onChange={onQuery}
        />
        {keyword && (
          <span className="muted" aria-live="polite">
            本页 {samples.length} / {preview.samples.length} 条
          </span>
        )}
      </div>
      {samples.length ? (
        <ul>
          {samples.map((sample) => {
            const { episode, annotations } = sample;
            return (
              <li key={sample.sample_id}>
                <button
                  type="button"
                  className="episode-select"
                  aria-current={
                    sample.sample_id === selectedID ? "true" : undefined
                  }
                  onClick={() => onSelect(sample.sample_id)}
                >
                  <strong>Episode {episode.episode_index}</strong>
                  {!!episode.tasks?.length && (
                    <span className="dataset-sample-task">
                      {episode.tasks.join("；")}
                    </span>
                  )}
                  <span>
                    {clock(episode.length / episode.fps)} ·{" "}
                    {episode.cameras.length} 机位
                  </span>
                </button>
                {!!annotations?.length && (
                  <button
                    className="episode-steps"
                    type="button"
                    aria-haspopup="dialog"
                    aria-label={"Episode " + episode.episode_index + " 步骤"}
                    onClick={() => onSelect(sample.sample_id, true)}
                  >
                    步骤 <span>{annotations.length}</span>
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      ) : (
        <div className="dataset-no-samples">
          <p className="muted">本页没有匹配的样本。</p>
          <button type="button" onClick={() => onQuery("")}>
            清空搜索
          </button>
        </div>
      )}
      {pageCount > 1 && (
        <div className="dataset-episodes-pages">
          <button
            type="button"
            aria-label="上一页"
            disabled={preview.page <= 1}
            onClick={() => onPage(preview.page - 1)}
          >
            <ChevronLeft size={16} aria-hidden />
          </button>
          <span>
            第 {preview.page} / {pageCount} 页
          </span>
          <button
            type="button"
            aria-label="下一页"
            disabled={preview.page >= pageCount}
            onClick={() => onPage(preview.page + 1)}
          >
            <ChevronRight size={16} aria-hidden />
          </button>
        </div>
      )}
    </nav>
  );
}
