/** 按 LeRobot 特征和轴名展示一段轨迹，与视频共用当前帧。 */
import { Activity } from "lucide-react";
import { useMemo, useState } from "react";
import type {
  PreviewSample,
  TrajectoryFeature,
} from "../../adapters/datasets/datasets";
import { ResourceFeedback } from "../../components/resource-feedback";
import { useEpisodeTrajectory } from "./use-episode-trajectory";
import "./episode-trajectory.css";

/** 预览只接受索引给出的窗口宽度和播放器时间。 */
type TrajectoryProps = {
  id: string;
  sample: PreviewSample;
  time: number;
  windowSize: number;
  /** 当前修订失效后重读样本库。 */
  onRefresh: () => void;
};

/** 保留特征原名，状态、动作及扩展特征独立选择，避免混淆指令和观测。 */
export function EpisodeTrajectory({
  id,
  sample,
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
  return (
    <section className="episode-trajectory" aria-label="帧数据">
      <header>
        <strong>
          <Activity size={16} aria-hidden />
          帧数据
        </strong>
        <span>
          帧 {frame}
          {value && <> · {value.timestamps[offset].toFixed(3)} s</>}
        </span>
      </header>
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
    </section>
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
        <span>帧 {start}</span>
        <span>帧 {start + values.length - 1}</span>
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
            <code>{feature.values[from + index][offset]}</code>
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
