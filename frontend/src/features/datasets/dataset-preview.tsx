/** 展示可分页的录制目录，选择器和视频随当前索引更新。 */
import { ChevronLeft, ChevronRight, Film, Video } from "lucide-react";
import { useCallback, useState } from "react";
import {
  getDatasetPreview,
  type Episode,
  type EpisodeCamera,
  type PreviewSample,
  type WorkflowAnnotation,
} from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { useResource } from "../shared/use-resource";
import { useDatasetVideo } from "./use-dataset-video";
import "./dataset-preview.css";

/** 内容页优先展示录制，目录读失败时仍保留外层存储登记。 */
export function DatasetBrowser({ id }: { id: string }) {
  const [page, setPage] = useState(1);
  const [episodeID, setEpisodeID] = useState<string>();
  const [cameraKey, setCameraKey] = useState<string>();
  const load = useCallback(
    (signal: AbortSignal) => getDatasetPreview(id, page, signal),
    [id, page],
  );
  const { value: preview, loading, error, retry } = useResource(load);
  const sample =
    preview?.samples.find((item) => item.sample_id === episodeID) ??
    preview?.samples[0];
  const cameras = sample?.episode.cameras ?? [];
  const camera =
    cameras.find((item) => item.camera_key === cameraKey) ?? cameras[0];
  const pageCount = preview
    ? Math.max(1, Math.ceil(preview.total / preview.page_size))
    : 1;

  return (
    <section
      className="card dataset-browser"
      aria-label="样本预览结果"
      aria-busy={loading}
    >
      <header className="dataset-browser-heading">
        <div>
          <h2>
            <Film aria-hidden="true" size={19} />
            录制浏览
          </h2>
          <p className="muted">选择一条 Episode 和相机机位，查看对应的视频。</p>
        </div>
        {preview && <span className="pill">{preview.total} 条 Episode</span>}
      </header>
      {loading && <Feedback kind="loading">正在读取 Episode…</Feedback>}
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
          <nav className="dataset-episodes" aria-label="选择 Episode">
            <h3>Episode 列表</h3>
            <ul>
              {preview.samples.map((item) => (
                <li key={item.sample_id}>
                  <button
                    type="button"
                    aria-current={item === sample ? "true" : undefined}
                    onClick={() => setEpisodeID(item.sample_id)}
                  >
                    <strong>Episode {item.episode.episode_index}</strong>
                    <span>
                      {seconds(item.episode.length / item.episode.fps)} ·{" "}
                      {item.episode.cameras.length} 个机位
                    </span>
                  </button>
                </li>
              ))}
            </ul>
            {pageCount > 1 && (
              <div className="dataset-episodes-pages">
                <button
                  type="button"
                  aria-label="上一页"
                  disabled={preview.page <= 1}
                  onClick={() => setPage(preview.page - 1)}
                >
                  <ChevronLeft size={16} aria-hidden="true" />
                </button>
                <span aria-live="polite">
                  {preview.page} / {pageCount}
                </span>
                <button
                  type="button"
                  aria-label="下一页"
                  disabled={preview.page >= pageCount}
                  onClick={() => setPage(preview.page + 1)}
                >
                  <ChevronRight size={16} aria-hidden="true" />
                </button>
              </div>
            )}
          </nav>
          <div className="dataset-episode-view">
            <h3>Episode {sample.episode.episode_index}</h3>
            <div
              className="dataset-camera-picker"
              role="group"
              aria-label="相机机位"
            >
              {cameras.map((item) => (
                <button
                  type="button"
                  key={item.camera_key}
                  aria-pressed={item === camera}
                  onClick={() => setCameraKey(item.camera_key)}
                >
                  <Video size={16} aria-hidden="true" />
                  {cameraLabel(item.camera_key)}
                </button>
              ))}
            </div>
            <div className="dataset-episode-content">
              {camera ? (
                <EpisodePlayer
                  key={
                    sample.sample_id +
                    ":" +
                    sample.input_revision +
                    ":" +
                    camera.camera_key
                  }
                  id={id}
                  sample={sample}
                  camera={camera}
                  onRefresh={retry}
                />
              ) : (
                <EmptyState icon={Video} title="该 Episode 没有相机视频" />
              )}
              <EpisodeFacts episode={sample.episode} camera={camera} />
            </div>
            {!!sample.annotations?.length && (
              <EpisodeAnnotations annotations={sample.annotations} />
            )}
          </div>
        </div>
      )}
    </section>
  );
}

/** PlayerProps 指定单个机位及索引失效时的重新读取动作。 */
type PlayerProps = {
  id: string;
  sample: PreviewSample;
  camera: EpisodeCamera;
  /** 刷新目录索引并按新修订重新构建播放器。 */
  onRefresh: () => void;
};

/** 播放服务端已切好的无音轨片段，保留浏览器进度与全屏控件。 */
function EpisodePlayer({ id, sample, camera, onRefresh }: PlayerProps) {
  const media = useDatasetVideo(id, sample, camera.camera_key);
  return (
    <div className="dataset-video-stage">
      {media.url && (
        <video
          src={media.url}
          controls
          playsInline
          preload="auto"
          aria-label={cameraLabel(camera.camera_key) + "视频"}
          onError={media.playbackFailed}
        />
      )}
      {media.error && (
        <Feedback
          kind="error"
          action={
            <button
              type="button"
              onClick={media.stale ? onRefresh : media.retry}
            >
              {media.stale ? "刷新录制列表" : "重新加载视频"}
            </button>
          }
        >
          {media.error}
        </Feedback>
      )}
      {!media.url && !media.error && <p role="status">正在加载视频…</p>}
    </div>
  );
}

/** 在当前 Episode 下展示保留的工作节点输出。 */
function EpisodeAnnotations({
  annotations,
}: {
  annotations: WorkflowAnnotation[];
}) {
  return (
    <section className="dataset-annotations" aria-label="工作流标注">
      <h3>工作流标注</h3>
      <dl>
        {annotations.map((entry, index) => (
          <div key={entry.node + ":" + entry.field + ":" + index}>
            <dt>
              {entry.node} · {entry.field}
            </dt>
            <dd>{entry.text}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

/** 将 Episode 本身与当前机位的时间范围分别标注。 */
function EpisodeFacts({
  episode,
  camera,
}: {
  episode: Episode;
  camera?: EpisodeCamera;
}) {
  return (
    <dl className="dataset-episode-facts" aria-label="录制信息">
      <div>
        <dt>帧数</dt>
        <dd>{episode.length}</dd>
      </div>
      <div>
        <dt>帧率</dt>
        <dd>{episode.fps} FPS</dd>
      </div>
      <div>
        <dt>录制时长</dt>
        <dd>{seconds(episode.length / episode.fps)}</dd>
      </div>
      {!!episode.tasks?.length && (
        <div className="dataset-camera-fact">
          <dt>任务</dt>
          <dd>{episode.tasks.join("；")}</dd>
        </div>
      )}
      {camera && (
        <>
          <div>
            <dt>片段时长</dt>
            <dd>{seconds(camera.to_seconds - camera.from_seconds)}</dd>
          </div>
          <div className="dataset-camera-fact">
            <dt>原始时间段</dt>
            <dd>
              {seconds(camera.from_seconds)} – {seconds(camera.to_seconds)}
            </dd>
          </div>
          <div className="dataset-camera-fact">
            <dt>机位键</dt>
            <dd>{camera.camera_key}</dd>
          </div>
        </>
      )}
    </dl>
  );
}

/** 优先用常见相机中文名；未知机位保留实际名称。 */
function cameraLabel(key: string) {
  const prefix = "observation.images.";
  const name = key.startsWith(prefix) ? key.slice(prefix.length) : key;
  if (name === "front") {
    return "前置相机";
  }
  if (name === "wrist") {
    return "腕部相机";
  }
  return name;
}

/** 展示到毫秒，避免录制索引的浮点误差干扰阅读。 */
function seconds(value: number) {
  return Number(value.toFixed(3)) + " 秒";
}
