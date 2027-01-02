/** 当前 Episode 的机位、播放器、时间轴与工作流标注在同一视图联动。 */
import {
  Camera,
  Columns2,
  Layers,
  Maximize,
  Pause,
  Play,
  SkipBack,
  SkipForward,
  Video,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type {
  EpisodeCamera,
  PreviewSample,
} from "../../adapters/datasets/datasets";
import { EmptyState, Feedback } from "../../components/feedback";
import { cameraLabel, clock } from "./episode-time";
import { depthPreviewURL } from "../../adapters/datasets/datasets";
import { timelineEntry } from "./result-draft";
import { Modal } from "../../components/modal";
import { AnnotationReview, isDepth } from "./annotation-review";
import type { ReviewDraft } from "./use-result-review";
import { EpisodeTrajectory } from "./episode-trajectory";
import { useTimelineEditor } from "./use-timeline-editor";
import { EpisodeTimeline } from "./episode-timeline";
import { useDatasetVideo } from "./use-dataset-video";
import { useEpisodePlayback } from "./use-episode-playback";

/** 预览仅消费已经过授权的样本概要；修订变化交给外层重读。 */
type EpisodePreviewProps = {
  stepsOpen: boolean;
  closeSteps: () => void;
  /** 编辑弹窗保留当前数据集名称，区分同一录制的不同工作流结果。 */
  datasetName?: string;
  /** 同步编辑状态，避免离开时丢失未确认的修改。 */
  onEditing?: (active: boolean) => void;
  initialTime?: number;
  draft?: ReviewDraft;
  result?: boolean;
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
  datasetName,
  stepsOpen,
  closeSteps,
  sample,
  onRefresh,
  draft,
  result,
  onEditing,
  initialTime,
}: EpisodePreviewProps) {
  const { episode, annotations } = sample;
  const { cameras } = episode;
  const firstDepth = annotations?.find(isDepth);
  const [depthID, setDepthID] = useState(firstDepth?.id);
  const depth = depthID
    ? annotations?.find((entry) => entry.id === depthID)
    : undefined;
  const [selected, setSelected] = useState(
    cameras.find((camera) => camera.camera_key === firstDepth?.camera_key)
      ?.camera_key ?? cameras[0]?.camera_key,
  );

  const primary = useMemo(() => timelineEntry(sample), [sample]);
  const recordingSource = sample.timeline_cleared
    ? "主轨已清空"
    : result
      ? "当前数据集沿用了原始录制的时间轴"
      : "原始录制的时间轴";
  const trackSource = sample.primary_action
    ? "主轨来源 · " + primary.node
    : recordingSource;
  const [multi, setMulti] = useState(false);
  const selectedCameras = cameras.filter(
    (camera) => camera.camera_key === selected,
  );
  const visibleCameras = multi
    ? [
        ...selectedCameras,
        ...cameras.filter((camera) => camera.camera_key !== selected),
      ].slice(0, multiViewLimit - (depth ? 1 : 0))
    : selectedCameras;
  const duration = episode.length / episode.fps;
  const playback = useEpisodePlayback(
    duration,
    episode.fps,
    !cameras.length && !!episode.trajectory_window,
    Math.min(initialTime ?? 0, duration),
  );
  // 播放时复用摘要，不随每次进度更新重新解析物品与动作。
  const track = episode.action_segments;
  const timeline = useTimelineEditor(
    sample,
    track ?? [],
    draft,
    playback.time,
    onEditing,
  );
  function toggleDepth(next: string) {
    const show = next !== depthID;
    setDepthID(show ? next : undefined);
    const source = annotations?.find((entry) => entry.id === next)?.camera_key;
    if (
      show &&
      source &&
      cameras.some((camera) => camera.camera_key === source)
    )
      setSelected(source);
  }

  /** 机位切换只暂停回放，新的片段会对齐到原来的时间。 */
  function selectCamera(key: string) {
    if (!multi && selected === key) {
      return;
    }
    playback.pause();
    setSelected(key);
    setMulti(false);
  }

  useEffect(() => {
    if (stepsOpen) playback.pause();
  }, [stepsOpen, playback.pause]);
  const content = (
    <article
      className="dataset-episode-view"
      aria-label={"Episode " + episode.episode_index}
    >
      <header className="dataset-episode-heading">
        <div>
          <h3>Episode {episode.episode_index}</h3>
          {sample.origin && (
            <p>
              来源 {sample.origin.source_key.slice(-8)} · 原 Episode{" "}
              {sample.origin.episode}
            </p>
          )}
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
            <dd>{episode.length} 帧</dd>
          </div>
        </dl>
      </header>
      {cameras.length || depth || episode.trajectory_window ? (
        <>
          <section className="dataset-playback" aria-label="录制播放器">
            {(cameras.length > 1 || firstDepth) && (
              <div
                className="dataset-camera-picker"
                role="group"
                aria-label="相机机位"
              >
                {cameras.length > 1 &&
                  cameras.map((camera) => (
                    <button
                      key={camera.camera_key}
                      type="button"
                      aria-pressed={!multi && selected === camera.camera_key}
                      onClick={() => selectCamera(camera.camera_key)}
                    >
                      <Camera size={15} aria-hidden />{" "}
                      {cameraLabel(camera.camera_key)}
                      {camera.depth_unit && " · 深度"}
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
                {firstDepth && (
                  <button
                    className="depth-toggle"
                    type="button"
                    aria-pressed={!!depth}
                    onClick={() => toggleDepth(depthID ?? firstDepth.id)}
                  >
                    <Layers size={15} aria-hidden />
                    深度图
                  </button>
                )}
              </div>
            )}
            {multi && cameras.length > visibleCameras.length && (
              <p className="muted dataset-multi-hint">
                并排显示 {visibleCameras.length} / {cameras.length}{" "}
                个机位。选择其他机位可单独查看。
              </p>
            )}
            <div
              className="dataset-media"
              data-split={!!depth && visibleCameras.length > 0}
            >
              {visibleCameras.length > 0 && (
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
              )}
              {depth && (
                <DepthVideo
                  key={depth.id}
                  id={id}
                  sample={sample}
                  annotation={depth.id}
                  cameraKey={depth.camera_key}
                  onAttach={playback.attach}
                  onTime={playback.update}
                />
              )}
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
        controls={
          !!(cameras.length || depth || episode.trajectory_window) && (
            <div
              className="dataset-transport"
              role="group"
              aria-label="播放控制"
            >
              <button
                type="button"
                className="primary"
                aria-label={playback.playing ? "暂停" : "播放"}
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
          )
        }
        segments={timeline.list}
        source={trackSource}
        editor={timeline.editor}
        onEdit={
          timeline.begin
            ? () => {
                playback.pause();
                timeline.begin?.();
              }
            : undefined
        }
        onPause={playback.pause}
        onTrial={playback.ready ? playback.trial : undefined}
        duration={duration}
        fps={episode.fps}
        time={playback.time}
        onSeek={playback.seek}
      />
      {!!episode.trajectory_window && (
        <EpisodeTrajectory
          id={id}
          sample={sample}
          windowSize={episode.trajectory_window}
          time={playback.time}
          segments={timeline.list}
          onRefresh={onRefresh}
        />
      )}
    </article>
  );
  const editor = timeline.editor;
  return (
    <>
      {stepsOpen && !!annotations?.length && (
        <Modal
          title={"Episode " + episode.episode_index + " · 步骤"}
          description={datasetName}
          wide
          className="annotation-dialog"
          onClose={closeSteps}
        >
          <AnnotationReview
            sample={sample}
            depthID={depthID}
            toggleDepth={(next) => {
              toggleDepth(next);
              closeSteps();
            }}
            seek={(seconds) => {
              if (Number.isFinite(seconds)) {
                playback.seek(seconds);
                closeSteps();
              }
            }}
          />
        </Modal>
      )}
      {!editor ? (
        content
      ) : (
        <Modal
          title={"编辑动作时间轴 · Episode " + episode.episode_index}
          description={datasetName}
          className="timeline-dialog"
          busy={editor.busy}
          onClose={() => {
            playback.pause();
            editor.cancel();
          }}
        >
          {content}
        </Modal>
      )}
    </>
  );
}

/** 单个机位负责下载和错误反馈，播放动作由共用播放器控制。 */
type TileEvents = {
  onAttach: (
    camera: EpisodeCamera,
    video: HTMLVideoElement,
    derived?: boolean,
  ) => () => void;
  onTime: (video: HTMLVideoElement) => void;
};

function CameraVideo({
  id,
  sample,
  camera,
  onRefresh,
  ...events
}: TileEvents &
  Pick<EpisodePreviewProps, "id" | "sample" | "onRefresh"> & {
    camera: EpisodeCamera;
  }) {
  const media = useDatasetVideo(id, sample, camera.camera_key);
  return (
    <VideoTile
      {...events}
      media={media}
      camera={camera}
      onRefresh={onRefresh}
      label={cameraLabel(camera.camera_key)}
      caption={sample.episode.trajectory_window ? camera.camera_key : undefined}
    />
  );
}

/** 深度估计取自单条示范，零点已是该示范开头，不能再叠加原片所在分片的偏移。 */
function DepthVideo({
  id,
  sample,
  annotation,
  cameraKey,
  ...events
}: TileEvents & {
  id: string;
  sample: PreviewSample;
  annotation: string;
  cameraKey?: string;
}) {
  const [failed, setFailed] = useState(false);
  const camera = useMemo(
    () => ({
      camera_key: annotation,
      from_seconds: 0,
      to_seconds: sample.episode.length / sample.episode.fps,
    }),
    [annotation, sample],
  );
  const media = {
    url: failed ? undefined : depthPreviewURL(id, sample, annotation),
    error: failed ? "深度画面暂时无法加载，原产物可能已过期。" : undefined,
    retry: () => setFailed(false),
    playbackFailed: () => setFailed(true),
  };
  return (
    <VideoTile
      {...events}
      derived
      camera={camera}
      label="深度图"
      caption={"伪彩深度图" + (cameraKey ? " · " + cameraLabel(cameraKey) : "")}
      media={media}
    />
  );
}

/** 共用画面、全屏和重试控件，单路失败时其余机位仍可操作。 */
function VideoTile({
  camera,
  media,
  onAttach,
  onTime,
  label,
  caption,
  onRefresh,
  derived,
}: TileEvents & {
  camera: EpisodeCamera;
  media: Pick<
    ReturnType<typeof useDatasetVideo>,
    "url" | "error" | "retry" | "playbackFailed" | "stale"
  > & { loaded?: () => void };
  label: string;
  caption?: string;
  onRefresh?: () => void;
  derived?: boolean;
}) {
  const key = camera.camera_key;
  const video = useRef<HTMLVideoElement>(null);
  const [fullscreenError, setFullscreenError] = useState(false);

  useEffect(() => {
    if (media.url && video.current) {
      return onAttach(camera, video.current, derived);
    }
  }, [camera, media.url, onAttach, derived]);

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
        <span title={derived ? "颜色表示相对远近" : key}>
          {caption || label}
          {camera.depth_unit && <> · 原生深度（{camera.depth_unit}）</>}
        </span>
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
            preload={derived ? "auto" : "metadata"}
            aria-label={label + "视频"}
            onTimeUpdate={(event) => onTime(event.currentTarget)}
            onEnded={(event) => onTime(event.currentTarget)}
            onLoadedMetadata={media.loaded}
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
