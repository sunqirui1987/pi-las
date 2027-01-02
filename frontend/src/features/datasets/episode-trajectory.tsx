/** 按 LeRobot 特征和轴名展示一段轨迹，与视频共用当前帧。 */
import { Activity, ChevronRight } from "lucide-react";
import { useMemo, useState } from "react";
import type {
  ActionSegment,
  PreviewSample,
  EpisodeTrajectory as Trajectory,
} from "../../adapters/datasets/datasets";
import { actionValue } from "./result-draft";
import { activeInstruction } from "./episode-time";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useEpisodeTrajectory } from "./use-episode-trajectory";
import { TrajectoryChart } from "./trajectory-chart";
import "./episode-trajectory.css";

/** 预览只接受索引给出的窗口宽度和播放器时间。 */
type TrajectoryProps = {
  id: string;
  sample: PreviewSample;
  segments?: ActionSegment[];
  time: number;
  windowSize: number;
  /** 当前修订失效后重读样本库。 */
  onRefresh: () => void;
};

/** 轨迹始终跟随播放位置，展开帧详情复用当前窗口。 */
export function EpisodeTrajectory(props: TrajectoryProps) {
  const [open, setOpen] = useState(false);
  const { id, sample, time, windowSize, onRefresh } = props;
  const { frame, offset, value, ...resource } = useEpisodeTrajectory(
    id,
    sample,
    time,
    windowSize,
  );
  return (
    <section className="episode-trajectory" aria-label="帧数据">
      <ResourceFeedback {...resource} />
      {resource.error && (
        <button type="button" onClick={onRefresh}>
          刷新录制列表
        </button>
      )}
      {!!value?.features.length && (
        <TrajectoryChart trajectory={value} offset={offset} />
      )}
      <button
        className="episode-disclosure frame-toggle"
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <Activity size={16} aria-hidden />
        帧数据
        <span>
          第 {frame + 1} 帧 / 共 {sample.episode.length} 帧
        </span>
        <ChevronRight aria-hidden size={16} />
      </button>
      {open && value && (
        <FrameDetails
          sample={sample}
          segments={props.segments}
          value={value}
          offset={offset}
        />
      )}
    </section>
  );
}

function FrameDetails({
  sample,
  segments,
  value,
  offset,
}: Pick<TrajectoryProps, "sample" | "segments"> & {
  value: Trajectory;
  offset: number;
}) {
  const frame = value.start + offset;
  const taskIndex = value.task_indices?.[offset];
  const task = taskIndex === undefined ? undefined : value.tasks?.[taskIndex];
  // 总任务由帧索引决定，只有已保存的主轨才提供对应的算子描述。
  const description = useMemo(() => {
    if (!sample.primary_action || sample.timeline_cleared) return;
    const entry = sample.annotations?.find(
      (item) => item.id === sample.primary_action,
    );
    if (entry?.operator_id !== "embodied_action_timeline") return;
    return actionValue(entry.text)?.task_description;
  }, [sample]);
  const instruction = activeInstruction(segments, frame, sample.episode.fps);
  const scores = Object.entries(value.scores?.[frame] ?? {});
  const events = value.language_events?.[frame] ?? [];
  return (
    <div className="frame-details">
      <dl className="frame-fields">
        <div>
          <dt>时间戳</dt>
          <dd>{value.timestamps[offset].toFixed(3)} s</dd>
        </div>
        {task && (
          <div>
            <dt>总任务</dt>
            <dd>{task}</dd>
          </div>
        )}
        {description && description !== task && (
          <div>
            <dt>算子任务描述</dt>
            <dd>{description}</dd>
          </div>
        )}
        {instruction && (
          <div>
            <dt>生效子任务</dt>
            <dd>{instruction.subtask}</dd>
          </div>
        )}
        {Object.entries(value.frame_annotations ?? {}).map(
          ([key, values]) =>
            values[frame] !== undefined && (
              <div key={key}>
                <dt>{key}</dt>
                <dd>{values[frame]}</dd>
              </div>
            ),
        )}
        {scores.map(([name, fields]) =>
          Object.entries(fields).map(([key, score]) => (
            <div key={JSON.stringify([name, key])}>
              <dt>
                评分 · {name} / {key}
              </dt>
              <dd>{score}</dd>
            </div>
          )),
        )}
        {events.map((event, i) => (
          <div key={i}>
            <dt>帧事件 · {event.role}</dt>
            <dd>
              {[
                event.camera,
                event.style,
                event.content,
                ...(event.tool_calls ?? []),
              ]
                .filter(Boolean)
                .join(" · ")}
            </dd>
          </div>
        ))}
      </dl>
      <details className="frame-index">
        <summary>LeRobot 帧索引与机位</summary>
        <dl className="frame-fields">
          <div>
            <dt>episode_index</dt>
            <dd>{sample.origin?.episode ?? sample.episode.episode_index}</dd>
          </div>
          <div>
            <dt>frame_index</dt>
            <dd>{frame}</dd>
          </div>
          {value.first_index !== undefined && (
            <div>
              <dt>原录制 index</dt>
              <dd>{value.first_index + offset}</dd>
            </div>
          )}
          {taskIndex !== undefined && (
            <div>
              <dt>task_index</dt>
              <dd>{taskIndex}</dd>
            </div>
          )}
          <div>
            <dt>timestamp</dt>
            <dd>{value.timestamps[offset].toFixed(6)} s</dd>
          </div>
          {sample.episode.cameras.map((camera) => {
            const time = camera.from_seconds + frame / sample.episode.fps;
            return (
              <div key={camera.camera_key}>
                <dt>{camera.camera_key}</dt>
                <dd>
                  {camera.depth_unit && <>原生深度（{camera.depth_unit}） · </>}
                  {time < camera.to_seconds
                    ? time.toFixed(6) + " s"
                    : "超出视频区间"}
                  <br />[{camera.from_seconds}, {camera.to_seconds}) s
                </dd>
              </div>
            );
          })}
        </dl>
      </details>
      {value.feature_specs && (
        <details className="frame-index">
          <summary>
            原录制特征 · {Object.keys(value.feature_specs).length} 项
          </summary>
          <dl className="frame-fields">
            {value.robot_type && (
              <div>
                <dt>robot_type</dt>
                <dd>{value.robot_type}</dd>
              </div>
            )}
            {Object.entries(value.feature_specs).map(([key, spec]) => (
              <div key={key}>
                <dt>{key}</dt>
                <dd>
                  {spec.dtype}
                  {spec.shape && " [" + spec.shape.join(", ") + "]"}
                </dd>
              </div>
            ))}
          </dl>
        </details>
      )}
    </div>
  );
}
