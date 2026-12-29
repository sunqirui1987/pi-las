/** 当前 Episode 的机位、播放器、时间轴与工作流标注在同一视图联动。 */
import {
  Camera,
  Columns2,
  FileText,
  Maximize,
  Pause,
  Play,
  SkipBack,
  SkipForward,
  Video,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type {
  EpisodeCamera,
  PreviewSample,
} from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { cameraLabel, clock } from "./episode-time";
import { reviewTimeline } from "./result-draft";
import { AnnotationReview } from "./annotation-review";
import type { ReviewDraft } from "./use-result-review";
import { EpisodeTimeline } from "./episode-timeline";
import { useDatasetVideo } from "./use-dataset-video";
import { useEpisodePlayback } from "./use-episode-playback";

/** 预览仅消费已经过授权的样本概要；修订变化交给外层重读。 */
type EpisodePreviewProps = {
  draft?: ReviewDraft;
  id: string;
  sample: PreviewSample;
  /** 重读预览目录、授权和录制修订。 */
  onRefresh: () => void;
};

/** 每次最多并排解码三个机位，限制视频下载和桌面占用。 */
const multiViewLimit = 3;

/** 切换样本时重置播放，切换机位时保留相对时刻和倍速。 */
export function EpisodePreview({
  id,
  sample,
  onRefresh,
  draft,
}: EpisodePreviewProps) {
  const { episode, annotations } = sample;
  const { cameras } = episode;
  const [selected, setSelected] = useState(cameras[0]?.camera_key);
  const [multi, setMulti] = useState(false);
  const selectedCameras = cameras.filter(
    (camera) => camera.camera_key === selected,
  );
  const visibleCameras = multi
    ? [
        ...selectedCameras,
        ...cameras.filter((camera) => camera.camera_key !== selected),
      ].slice(0, multiViewLimit)
    : selectedCameras;
  const duration = episode.length / episode.fps;
  const playback = useEpisodePlayback(duration, episode.fps);

  /** 机位切换只暂停回放，新的片段会对齐到原来的时间。 */
  function selectCamera(key: string) {
    if (!multi && selected === key) {
      return;
    }
    playback.pause();
    setSelected(key);
    setMulti(false);
  }

  return (
    <article
      className="dataset-episode-view"
      aria-label={"Episode " + episode.episode_index}
    >
      <header className="dataset-episode-heading">
        <div>
          <h3>Episode {episode.episode_index}</h3>
          {!!episode.tasks?.length && <p>{episode.tasks.join("；")}</p>}
        </div>
        <dl className="dataset-episode-facts" aria-label="录制信息">
          <div>
            <dt>时长</dt>
            <dd>{clock(duration, true)}</dd>
          </div>
          <div>
            <dt>帧率</dt>
            <dd>{episode.fps} FPS</dd>
          </div>
          <div>
            <dt>帧数</dt>
            <dd>{episode.length}</dd>
          </div>
        </dl>
      </header>
      {cameras.length ? (
        <>
          <section className="dataset-playback" aria-label="录制播放器">
            <div
              className="dataset-camera-picker"
              role="group"
              aria-label="相机机位"
            >
              {cameras.map((camera) => (
                <button
                  key={camera.camera_key}
                  type="button"
                  aria-pressed={!multi && selected === camera.camera_key}
                  onClick={() => selectCamera(camera.camera_key)}
                >
                  <Camera size={15} aria-hidden />{" "}
                  {cameraLabel(camera.camera_key)}
                </button>
              ))}
              {cameras.length > 1 && (
                <button
                  type="button"
                  aria-pressed={multi}
                  onClick={() => {
                    if (!multi) {
                      playback.pause();
                      setMulti(true);
                    }
                  }}
                >
                  <Columns2 size={15} aria-hidden /> 多视角
                </button>
              )}
            </div>
            {multi && cameras.length > multiViewLimit && (
              <p className="muted dataset-multi-hint">
                并排显示 {visibleCameras.length} / {cameras.length}{" "}
                个机位。选择其他机位可单独查看。
              </p>
            )}
            <div className="dataset-video-grid" data-multi={multi}>
              {visibleCameras.map((camera) => (
                <CameraVideo
                  key={camera.camera_key}
                  id={id}
                  sample={sample}
                  camera={camera}
                  onRefresh={onRefresh}
                  onAttach={playback.attach}
                  onTime={playback.update}
                />
              ))}
            </div>
            <div
              className="dataset-transport"
              role="group"
              aria-label="播放控制"
            >
              <button
                type="button"
                className="primary"
                disabled={!playback.ready}
                onClick={playback.playing ? playback.pause : playback.play}
              >
                {playback.playing ? (
                  <Pause size={15} aria-hidden />
                ) : (
                  <Play size={15} aria-hidden />
                )}
                {playback.playing ? "暂停" : "播放"}
              </button>
              <button
                type="button"
                aria-label="上一帧"
                title="上一帧"
                disabled={!playback.ready}
                onClick={() => playback.step(-1)}
              >
                <SkipBack size={16} aria-hidden />
              </button>
              <button
                type="button"
                aria-label="下一帧"
                title="下一帧"
                disabled={!playback.ready}
                onClick={() => playback.step(1)}
              >
                <SkipForward size={16} aria-hidden />
              </button>
              <span className="dataset-transport-time">
                {clock(playback.time, true)}{" "}
                <span>/ {clock(duration, true)}</span>
              </span>
              <select
                aria-label="播放速度"
                value={playback.rate}
                onChange={(event) =>
                  playback.changeRate(Number(event.currentTarget.value))
                }
              >
                {[0.5, 1, 1.5, 2].map((rate) => (
                  <option key={rate} value={rate}>
                    {rate}×
                  </option>
                ))}
              </select>
            </div>
            {playback.error && (
              <Feedback kind="error">{playback.error}</Feedback>
            )}
          </section>
        </>
      ) : (
        <EmptyState icon={Video} title="该 Episode 没有相机视频" />
      )}
      <EpisodeTimeline
        segments={reviewTimeline(sample, draft?.changes)}
        duration={duration}
        fps={episode.fps}
        time={playback.time}
        onSeek={playback.seek}
      />
      <section className="dataset-annotations" aria-label="工作流标注">
        <header>
          <h3>
            <FileText size={16} aria-hidden /> 工作流标注
          </h3>
          <span className="muted">{annotations?.length ?? 0} 条</span>
        </header>
        {draft && annotations?.length ? (
          annotations.map((entry) => (
            <AnnotationReview
              key={entry.id}
              draft={draft}
              entry={entry}
              episode={episode.episode_index}
              duration={duration}
              seek={playback.seek}
            />
          ))
        ) : annotations?.length ? (
          <dl>
            {annotations.map((entry) => (
              <div key={entry.id}>
                <dt>
                  {entry.node} · {entry.field}
                </dt>
                <dd>{entry.text}</dd>
              </div>
            ))}
          </dl>
        ) : (
          <p className="muted">此 Episode 暂无工作流标注。</p>
        )}
      </section>
    </article>
  );
}

/** 单个机位负责下载和错误反馈，播放动作由共用播放器控制。 */
type CameraVideoProps = EpisodePreviewProps & {
  camera: EpisodeCamera;
  /** 注册视频元素，返回清理注册和事件监听的函数。 */
  onAttach: (key: string, video: HTMLVideoElement) => () => void;
  /** 通知播放器该机位的时间变化或片尾事件。 */
  onTime: (video: HTMLVideoElement) => void;
};

/** 卸载机位时取消下载并释放 Blob，不让切换后的播放器继续读旧片段。 */
function CameraVideo({
  id,
  sample,
  camera,
  onRefresh,
  onAttach,
  onTime,
}: CameraVideoProps) {
  const key = camera.camera_key;
  const media = useDatasetVideo(id, sample, key);
  const video = useRef<HTMLVideoElement>(null);
  const [fullscreenError, setFullscreenError] = useState(false);
  const label = cameraLabel(key);
  useEffect(() => {
    if (media.url && video.current) {
      return onAttach(key, video.current);
    }
  }, [key, media.url, onAttach]);

  /** 优先用浏览器全屏查看当前机位，失败时保留正在播放的画面。 */
  function fullscreen() {
    const element = video.current;
    if (element?.requestFullscreen) {
      setFullscreenError(false);
      void element.requestFullscreen().catch(() => setFullscreenError(true));
    }
  }

  return (
    <figure className="dataset-video-tile">
      <figcaption>
        {label}
        {media.url && document.fullscreenEnabled && (
          <button
            type="button"
            aria-label={"全屏查看" + label}
            title="全屏"
            onClick={fullscreen}
          >
            <Maximize size={15} aria-hidden />
          </button>
        )}
      </figcaption>
      {fullscreenError && (
        <Feedback kind="error">当前浏览器无法打开全屏。</Feedback>
      )}
      <div className="dataset-video-stage">
        {media.url && (
          <video
            ref={video}
            src={media.url}
            playsInline
            muted
            preload="auto"
            aria-label={label + "视频"}
            onTimeUpdate={(event) => onTime(event.currentTarget)}
            onEnded={(event) => onTime(event.currentTarget)}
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
    </figure>
  );
}
