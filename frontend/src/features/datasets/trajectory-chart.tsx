/** 按轴比较同一帧的观测与控制指令，曲线和读数共用窗口内的帧偏移。 */
import { useMemo, useState } from "react";
import type {
  EpisodeTrajectory,
  TrajectoryFeature,
} from "../../adapters/datasets/datasets";

type Series = { key: string; values: number[] };
type Axis = { name: string; unit: string; series: Series[] };

/** 仅按唯一的轴名和单位合并，保留未配对的轴及扩展字段。 */
function collectAxes(features: TrajectoryFeature[]) {
  const axes: Axis[] = [];
  const state = features.find(({ key }) => key === "observation.state");
  const action = features.find(({ key }) => key === "action");
  const actionIndex = new Map<string, number>();
  const ambiguous = new Set<string>();
  for (const feature of [state, action]) {
    const seen = new Set<string>();
    feature?.names.forEach((name, i) => {
      if (seen.has(name)) ambiguous.add(name);
      seen.add(name);
      if (feature === action) actionIndex.set(name, i);
    });
  }
  state?.names.forEach((name, i) => {
    const unit = state.units?.[i] ?? "";
    const series = [{ key: state.key, values: state.values[i] }];
    const j = actionIndex.get(name);
    if (
      action &&
      name &&
      !ambiguous.has(name) &&
      j !== undefined &&
      (action.units?.[j] ?? "") === unit
    ) {
      series.push({ key: action.key, values: action.values[j] });
      actionIndex.delete(name);
    }
    axes.push({ name, unit, series });
  });
  for (const feature of features) {
    if (feature === state) continue;
    const { key, names, units, values } = feature;
    names.forEach((name, i) => {
      if (feature === action && !actionIndex.has(name)) return;
      axes.push({
        name: feature === action ? name : key + " · " + name,
        unit: units?.[i] ?? "",
        series: [{ key, values: values[i] }],
      });
    });
  }
  return axes;
}

/** 保留每段极值和首尾帧，长窗口的 SVG 大小与绘图区宽度相当。 */
function samplePoints(values: number[]) {
  if (values.length === 1) return [0, 0];
  const points: number[] = [];
  const step = Math.ceil(values.length / 320);
  for (let start = 0; start < values.length; start += step) {
    let min = start;
    let max = start;
    for (let i = start + 1; i < Math.min(values.length, start + step); i++) {
      if (values[i] < values[min]) min = i;
      if (values[i] > values[max]) max = i;
    }
    if (start === 0 && min !== 0 && max !== 0) points.push(0);
    points.push(Math.min(min, max));
    if (min !== max) points.push(Math.max(min, max));
  }
  if (points.at(-1) !== values.length - 1) points.push(values.length - 1);
  return points;
}

/** 每一行内共用纵轴范围，常量居中，单帧也显示水平线。 */
function plot(axis: Axis) {
  let low = Infinity;
  let high = -Infinity;
  const samples = axis.series.map(({ key, values }) => {
    const points = samplePoints(values);
    for (const i of points) {
      low = Math.min(low, values[i]);
      high = Math.max(high, values[i]);
    }
    return { key, values, points };
  });
  const lines = samples.map(({ key, values, points }) => {
    const coordinates = points.map((i, index) => {
      const x =
        values.length === 1 ? 600 * index : (600 * i) / (values.length - 1);
      const y =
        high === low ? 50 : 94 - ((values[i] - low) * 88) / (high - low);
      return x.toFixed(2) + "," + y.toFixed(2);
    });
    return { key, values, points: coordinates.join(" ") };
  });
  return { name: axis.name, unit: axis.unit, low, high, lines };
}

function reading(value: number) {
  return value !== 0 && (Math.abs(value) < 0.1 || Math.abs(value) >= 1e5)
    ? value.toPrecision(2)
    : value.toFixed(1);
}

const pageSize = 16;

export function TrajectoryChart({
  trajectory,
  offset,
}: {
  trajectory: EpisodeTrajectory;
  offset: number;
}) {
  const { start, features, timestamps } = trajectory;
  const [from, setFrom] = useState(0);
  const axes = useMemo(() => collectAxes(features), [features]);
  const rows = useMemo(
    () => axes.slice(from, from + pageSize).map(plot),
    [axes, from],
  );
  const cursor =
    timestamps.length === 1 ? 50 : (offset * 100) / (timestamps.length - 1);
  return (
    <section className="trajectory-chart" aria-label="关节轨迹">
      <div className="trajectory-legend">
        <strong>关节</strong>
        {features.map(({ key }) => (
          <code key={key} data-feature={key}>
            {key}
          </code>
        ))}
        <span>
          第 {start + 1}–{start + timestamps.length} 帧
        </span>
      </div>
      {rows.map(({ name, unit, low, high, lines }, index) => (
        <div className="trajectory-row" key={from + index}>
          <div className="trajectory-axis">
            <span title={name}>{name}</span>
            <small title={low + " – " + high + " " + unit}>
              {reading(low)} – {reading(high)} {unit}
            </small>
          </div>
          <div
            className="trajectory-plot"
            role="img"
            aria-label={name + " 变化曲线"}
          >
            <svg viewBox="0 0 600 100" preserveAspectRatio="none" aria-hidden>
              {lines.map(({ key, points }) => (
                <polyline
                  key={key}
                  data-feature={key}
                  points={points}
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.6"
                  strokeDasharray={key === "action" ? "4 3" : undefined}
                  vectorEffect="non-scaling-stroke"
                />
              ))}
            </svg>
            <span style={{ left: cursor + "%" }} />
          </div>
          <div className="trajectory-values">
            {lines.map(({ key, values }) => (
              <span
                key={key}
                data-feature={key}
                aria-label={key + " " + values[offset] + " " + unit}
                title={key + " · " + values[offset] + " " + unit}
              >
                {reading(values[offset])}
              </span>
            ))}
          </div>
        </div>
      ))}
      {axes.length > pageSize && (
        <div className="trajectory-pages">
          <button
            type="button"
            disabled={from === 0}
            onClick={() => setFrom(from - pageSize)}
          >
            上一组
          </button>
          <span>
            {from + 1}–{Math.min(from + pageSize, axes.length)} / {axes.length}
          </span>
          <button
            type="button"
            disabled={from + pageSize >= axes.length}
            onClick={() => setFrom(from + pageSize)}
          >
            下一组
          </button>
        </div>
      )}
    </section>
  );
}
