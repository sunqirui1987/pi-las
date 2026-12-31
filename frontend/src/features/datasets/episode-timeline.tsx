/** 使用 Episode 相对秒数定位播放和动作分段。 */
import { ScanLine } from "lucide-react";
import type { CSSProperties } from "react";
import type { ActionSegment } from "../../adapters/datasets/datasets";
import { EpisodeActionTrack } from "./episode-action-track";
import { clock } from "./episode-time";

/** 时间轴接收以秒为单位的播放位置与录制时长。 */
type TimelineProps = {
  segments?: ActionSegment[];
  showEmpty?: boolean;
  duration: number;
  fps: number;
  time: number;
  /** 将播放器定位到指定的 Episode 相对秒数。 */
  onSeek: (time: number) => void;
};

/** 在共用刻度下突出动作分段，定位作用于所有已加载的画面。 */
export function EpisodeTimeline({
  segments,
  showEmpty = true,
  duration,
  fps,
  time,
  onSeek,
}: TimelineProps) {
  const ticks = [0, 0.25, 0.5, 0.75, 1];
  return (
    <section className="dataset-timeline" aria-label="录制时间轴">
      <header>
        <h3>
          <ScanLine size={16} aria-hidden /> 录制时间轴
        </h3>
        <span className="dataset-timeline-clock">
          {clock(time, true)} <span>/ {clock(duration, true)}</span>
        </span>
      </header>
      <div
        className="dataset-timeline-body"
        style={
          {
            "--episode-progress": (100 * time) / duration + "%",
          } as CSSProperties
        }
      >
        <input
          type="range"
          aria-label="录制时间位置"
          aria-valuetext={clock(time, true)}
          min={0}
          max={duration}
          step={1 / fps}
          value={time}
          onChange={(event) => onSeek(event.currentTarget.valueAsNumber)}
        />
        <div className="dataset-ticks" aria-hidden>
          {ticks.map((fraction) => (
            <span key={fraction} style={{ left: fraction * 100 + "%" }}>
              {clock(duration * fraction, duration < 12)}
            </span>
          ))}
        </div>
        {segments?.length ? (
          <EpisodeActionTrack
            segments={segments}
            duration={duration}
            time={time}
            onSeek={onSeek}
          />
        ) : (
          showEmpty && (
            <p className="dataset-action-caption muted">
              此 Episode 暂无动作标注。
            </p>
          )
        )}
      </div>
    </section>
  );
}
