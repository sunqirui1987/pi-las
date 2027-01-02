/** 按 LeRobot 特征和轴名展示一段轨迹，与视频共用当前帧。 */
import { Activity, ChevronRight } from "lucide-react";
import { useMemo, useState } from "react";
import type {
  ActionSegment,
  PreviewSample,
  TrajectoryFeature,
} from "../../adapters/datasets/datasets";
import { actionValue } from "./result-draft";
import { activeInstruction } from "./episode-time";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useEpisodeTrajectory } from "./use-episode-trajectory";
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

/** 保留特征原名，状态、动作及扩展特征独立选择，避免混淆指令和观测。 */
export function EpisodeTrajectory(props: TrajectoryProps) {
  const [open, setOpen] = useState(false);
  const { length, fps } = props.sample.episode;
  const frame = Math.min(length - 1, Math.floor(props.time * fps + 1e-6));
  return (
    <section className="episode-trajectory" aria-label="帧数据">
      <button
        className="episode-disclosure frame-toggle"
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <Activity size={16} aria-hidden />
        帧数据
        <span>
          第 {frame + 1} 帧 / 共 {length} 帧
        </span>
        <ChevronRight aria-hidden size={16} />
      </button>
      {open && <FrameDetails {...props} />}
    </section>
  );
}

/** 展开后才请求对应的轨迹窗口。 */
function FrameDetails({
  id,
  sample,
  segments,
  time,
  windowSize,
  onRefresh,
}: TrajectoryProps) {
  const { frame, offset, value, ...resource } = useEpisodeTrajectory(
    id,
    sample,
    time,
    windowSize,
  );
  const [selected, select] = useState("");
  const feature =
    value?.features.find((item) => item.key === selected) ?? value?.features[0];
  const taskIndex = value?.task_indices?.[offset];
  const task = taskIndex === undefined ? undefined : value?.tasks?.[taskIndex];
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
  const scores = Object.entries(value?.scores?.[frame] ?? {});
  const events = value?.language_events?.[frame] ?? [];
  return (
    <div className="frame-details">
      {value && (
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
      )}
      {value && (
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
                    {camera.depth_unit && (
                      <>原生深度（{camera.depth_unit}） · </>
                    )}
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
      )}
      {value?.feature_specs && (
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
      <ResourceFeedback {...resource} />
      {resource.error && (
        <button type="button" onClick={onRefresh}>
          刷新录制列表
        </button>
      )}
      {value && feature && (
        <>
          <div className="trajectory-features">
            {value.features.map((item) => (
              <button
                key={item.key}
                type="button"
                aria-pressed={item === feature}
                onClick={() => select(item.key)}
              >
                {item.key}
              </button>
            ))}
          </div>
          <FeatureTrace
            key={feature.key}
            feature={feature}
            offset={offset}
            start={value.start}
          />
        </>
      )}
    </div>
  );
}

/** 取每段内的极值并按时间排序，缩小长序列时保留短促的峰值。 */
function plot(values: number[]) {
  let low = Infinity;
  let high = -Infinity;
  const points: number[] = [];
  const width = Math.ceil(values.length / 320);
  for (let first = 0; first < values.length; first += width) {
    let min = first;
    let max = first;
    for (let i = first + 1; i < Math.min(values.length, first + width); i++) {
      if (values[i] < values[min]) {
        min = i;
      }
      if (values[i] > values[max]) {
        max = i;
      }
    }
    low = Math.min(low, values[min]);
    high = Math.max(high, values[max]);
    points.push(Math.min(min, max));
    if (min !== max) {
      points.push(Math.max(min, max));
    }
  }
  points.push(values.length - 1);
  /** 横坐标固定对应窗口内的帧号。 */
  function x(i: number) {
    return values.length === 1 ? 300 : (i * 600) / (values.length - 1);
  }
  /** 恒定读数居中显示，避免把噪声或零值映射为无效坐标。 */
  function y(i: number) {
    return low === high ? 50 : 94 - ((values[i] - low) * 88) / (high - low);
  }
  return { x, y, line: points.map((i) => x(i) + "," + y(i)).join(" ") };
}

/** 轴列表只挂载当前页，图形只在切换轴或窗口时重新计算。 */
function FeatureTrace({
  feature,
  offset,
  start,
}: {
  feature: TrajectoryFeature;
  offset: number;
  start: number;
}) {
  const [axis, choose] = useState(0);
  const values = feature.values[axis];
  const chart = useMemo(() => plot(values), [values]);
  const pageSize = 16;
  const from = Math.floor(axis / pageSize) * pageSize;
  return (
    <div className="trajectory-trace" data-action={feature.key === "action"}>
      <div
        className="trajectory-plot"
        role="img"
        aria-label={feature.names[axis] + " 变化曲线"}
      >
        <svg viewBox="0 0 600 100" preserveAspectRatio="none" aria-hidden>
          <path
            d="M0 6H600 M0 50H600 M0 94H600"
            stroke="var(--border)"
            fill="none"
          />
          <polyline
            points={chart.line}
            stroke="currentColor"
            fill="none"
            strokeWidth="1.75"
            vectorEffect="non-scaling-stroke"
          />
        </svg>
        <span style={{ left: chart.x(offset) / 6 + "%" }}>
          <i style={{ top: chart.y(offset) + "%" }} />
        </span>
      </div>
      <div className="trajectory-range">
        <span>第 {start + 1} 帧</span>
        <span>第 {start + values.length} 帧</span>
      </div>
      <div className="trajectory-axes">
        {feature.names.slice(from, from + pageSize).map((name, index) => (
          <button
            type="button"
            key={from + index}
            aria-pressed={axis === from + index}
            onClick={() => choose(from + index)}
          >
            <span>{name}</span>
            <code>
              {feature.values[from + index][offset]}{" "}
              {feature.units?.[from + index]}
            </code>
          </button>
        ))}
      </div>
      {feature.names.length > pageSize && (
        <div className="trajectory-pages">
          <button
            type="button"
            disabled={from === 0}
            onClick={() => choose(from - pageSize)}
          >
            上一组
          </button>
          <span>
            {from + 1}–{Math.min(from + pageSize, feature.names.length)} /{" "}
            {feature.names.length}
          </span>
          <button
            type="button"
            disabled={from + pageSize >= feature.names.length}
            onClick={() => choose(from + pageSize)}
          >
            下一组
          </button>
        </div>
      )}
    </div>
  );
}
