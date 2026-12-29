/** 以颜色和名称展示连续动作，使用时间轴相同的相对时间进行定位。 */
import type { ActionSegment } from "../../adapters/datasets/datasets";
import { clock } from "./episode-time";

/** 动作轨道消费已由索引校验的区间和当前播放位置。 */
type ActionTrackProps = {
  segments: ActionSegment[];
  duration: number;
  time: number;
  /** 定位到指定的相对秒数。 */
  onSeek: (seconds: number) => void;
};

/** 常见动作在不同样本中使用同一标签、颜色和纹理。 */
const standardActions = new Map([
  ["approach", { label: "接近", color: "blue" }],
  ["grasp", { label: "抓取", color: "amber" }],
  ["transport", { label: "搬运", color: "deep" }],
  ["release", { label: "放下", color: "green" }],
]);

/** 自定义动作沿用原名称，在同一条轨道内分配颜色。 */
const customColors = ["violet", "teal", "rose", "indigo", "ochre", "slate"];

/** 编号与图例绑定，使短色块和重复动作也能辨认。 */
type ActionLabel = { number: number; label: string; color: string };

/** 展示片段的起止时间，供当前段说明和键盘导航使用。 */
function actionRange(segment: ActionSegment) {
  return clock(segment.start, true) + "–" + clock(segment.end, true);
}

/** 用片段真实起止时间绘制可跳转色块，空档保留在对应位置。 */
export function EpisodeActionTrack({
  segments,
  duration,
  time,
  onSeek,
}: ActionTrackProps) {
  const current = segments.find(
    ({ start, end }) => time >= start && time < end,
  );
  const labels = new Map<string, ActionLabel>();
  let custom = 0;
  const entries = segments.map((segment) => {
    let action = labels.get(segment.skill);
    if (!action) {
      const standard = standardActions.get(segment.skill);
      action = {
        label: standard?.label ?? segment.skill,
        color: standard?.color ?? customColors[custom % customColors.length],
        number: labels.size + 1,
      };
      labels.set(segment.skill, action);
      if (!standard) {
        custom += 1;
      }
    }
    return { segment, action, range: actionRange(segment) };
  });
  const active = entries.find(({ segment }) => segment === current);
  return (
    <div className="dataset-action-row">
      <div className="dataset-action-track" role="group" aria-label="动作分段">
        {entries.map(({ segment, action, range }) => (
          <button
            key={segment.start}
            type="button"
            className="dataset-action-segment"
            aria-label={
              range + " · " + action.label + " · " + segment.description
            }
            aria-current={active?.segment === segment ? "true" : undefined}
            title={range + " · " + action.label + " · " + segment.description}
            data-action-color={action.color}
            onClick={() => onSeek(segment.start)}
            style={{
              left: (100 * segment.start) / duration + "%",
              width: (100 * (segment.end - segment.start)) / duration + "%",
            }}
          >
            <span className="dataset-action-segment-content" aria-hidden>
              <span className="dataset-action-number">{action.number}</span>
              <span className="dataset-action-segment-label">
                {action.label}
              </span>
            </span>
          </button>
        ))}
      </div>
      <ul className="dataset-action-legend" aria-label="动作图例">
        {Array.from(labels.values(), ({ number, label, color }) => (
          <li key={number}>
            <span
              className="dataset-action-swatch"
              data-action-color={color}
              aria-hidden
            >
              {number}
            </span>
            {label}
          </li>
        ))}
      </ul>
      <div className="dataset-action-caption">
        {active ? (
          <>
            <div>
              <strong>{active.action.label}</strong>{" "}
              <span className="dataset-action-time">{active.range}</span>
            </div>
            <p>{active.segment.description}</p>
          </>
        ) : (
          <p className="muted">当前位置没有动作标注。</p>
        )}
      </div>
      <details className="dataset-action-list">
        <summary>查看全部 {entries.length} 段动作</summary>
        <ol>
          {entries.map(({ segment, action, range }) => (
            <li key={segment.start}>
              <button
                type="button"
                aria-current={active?.segment === segment ? "true" : undefined}
                onClick={() => onSeek(segment.start)}
              >
                <span
                  className="dataset-action-swatch"
                  data-action-color={action.color}
                  aria-hidden
                >
                  {action.number}
                </span>
                <span>
                  <strong>{action.label}</strong>{" "}
                  <span className="dataset-action-time">{range}</span>
                  <span className="dataset-action-description">
                    {segment.description}
                  </span>
                </span>
              </button>
            </li>
          ))}
        </ol>
      </details>
    </div>
  );
}
