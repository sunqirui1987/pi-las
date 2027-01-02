/** 样本库只筛选已读取的本页，选中样本由外层持有。 */
import { useMemo } from "react";
import {
  Activity,
  Camera,
  ChevronLeft,
  ChevronRight,
  ListVideo,
} from "lucide-react";
import type { DatasetPreview } from "../../adapters/datasets/datasets";
import { SearchField } from "../../components/collection-panel";
import { useEpisodeThumbnails } from "./use-episode-thumbnails";

/** 样本库只发出选择、搜索和翻页意图。 */
type EpisodeLibraryProps = {
  id: string;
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

/** 显示缩略图、录制时长和帧数，搜索时保留正在查看的样本。 */
export function EpisodeLibrary({
  id,
  preview,
  selectedID,
  query,
  onQuery,
  onSelect,
  onPage,
}: EpisodeLibraryProps) {
  const keyword = query.trim().toLowerCase();
  const samples = useMemo(
    () =>
      preview.samples.filter(({ episode, sample_id }) =>
        [
          "Episode " + episode.episode_index,
          sample_id,
          ...(episode.tasks ?? []),
        ].some((value) => value.toLowerCase().includes(keyword)),
      ),
    [preview.samples, keyword],
  );
  const list = useEpisodeThumbnails(id, samples);
  const commonTask = preview.samples.every(
    ({ episode }) =>
      episode.tasks?.join("；") ===
      preview.samples[0].episode.tasks?.join("；"),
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
        <ul ref={list} data-common-task={commonTask}>
          {samples.map((sample, index) => {
            const { episode, annotations } = sample;
            const task = episode.tasks?.join("；");
            return (
              <li
                key={JSON.stringify([
                  id,
                  sample.sample_id,
                  sample.input_revision,
                ])}
              >
                <button
                  type="button"
                  className="episode-select"
                  title={task}
                  aria-current={
                    sample.sample_id === selectedID ? "true" : undefined
                  }
                  onClick={() => onSelect(sample.sample_id)}
                >
                  <span className="episode-thumbnail" aria-hidden>
                    {episode.cameras.length ? (
                      <>
                        <Camera size={17} />
                        <canvas width={160} height={96} data-index={index} />
                      </>
                    ) : (
                      <Activity size={17} />
                    )}
                  </span>
                  <strong>Episode {episode.episode_index}</strong>
                  <span className="episode-duration">
                    {(episode.length / episode.fps).toFixed(1)} 秒 ·{" "}
                    {episode.length} 帧
                  </span>
                  {task && <span className="dataset-sample-task">{task}</span>}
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
