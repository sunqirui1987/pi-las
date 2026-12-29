/** 共用公开演示与算子限制，不把测试草稿或回执地址作为媒体来源。 */
import { useRef, useState, type ReactNode } from "react";
import {
  operatorComparison,
  type OperatorDetailData,
} from "../../adapters/operators/catalog";

/** 以用户操作的播放器为准，同步对照视频的播放、定位与暂停。 */
export function OperatorDemo({
  item,
  children,
}: {
  item: OperatorDetailData;
  children?: ReactNode;
}) {
  const videos = useRef<(HTMLVideoElement | null)[]>([]);
  const [error, setError] = useState("");
  const clips = operatorComparison(item);
  if (!clips.length) {
    return children ?? null;
  }

  /** 网络缓冲期间允许短暂偏移，避免两个播放器的定位事件互相触发。 */
  function align(source: HTMLVideoElement, other: HTMLVideoElement) {
    if (Math.abs(other.currentTime - source.currentTime) > 0.1) {
      other.currentTime = source.currentTime;
    }
  }

  /** 播放失败时保留原片入口，用户仍可通过原生控件单独播放。 */
  async function play(source: HTMLVideoElement, index: number) {
    const other = videos.current[1 - index];
    if (!other || !other.paused || source.paused) {
      return;
    }
    setError("");
    align(source, other);
    try {
      await other.play();
      if (source.paused || !source.isConnected) {
        other.pause();
        return;
      }
      align(source, other);
    } catch {
      if (source.isConnected && !source.paused) {
        setError("同步播放失败，可单独播放或查看原片。");
      }
    }
  }

  return (
    <>
      <div className="operator-comparison">
        {clips.map(({ label, original, preview, poster }, index) => (
          <figure key={preview}>
            <figcaption>
              <strong>{label}</strong>
              <a
                href={original}
                target="_blank"
                rel="noreferrer"
                aria-label={label + "原片"}
              >
                查看原片 ↗
              </a>
            </figcaption>
            <video
              ref={(video) => {
                videos.current[index] = video;
              }}
              aria-label={label + "演示视频"}
              src={preview}
              poster={poster}
              controls
              playsInline
              muted
              preload="none"
              onPlay={(event) => void play(event.currentTarget, index)}
              onPause={(event) => {
                if (event.currentTarget.paused) {
                  videos.current[1 - index]?.pause();
                }
              }}
              onSeeked={(event) => {
                const other = videos.current[1 - index];
                if (other && !other.seeking) {
                  align(event.currentTarget, other);
                }
              }}
              onRateChange={(event) => {
                const other = videos.current[1 - index];
                if (
                  other &&
                  other.playbackRate !== event.currentTarget.playbackRate
                ) {
                  other.playbackRate = event.currentTarget.playbackRate;
                }
              }}
              onError={() => setError("预览加载失败，请查看原片。")}
            />
          </figure>
        ))}
        {children}
      </div>
      {error && <p role="alert">{error}</p>}
    </>
  );
}

/** 详情文档与测试区读取同一份后端限制，测试区默认收起。 */
export function OperatorLimits({
  item,
  compact = false,
}: {
  item: OperatorDetailData;
  compact?: boolean;
}) {
  if (!item.limits?.length) {
    return null;
  }
  const rows = (
    <dl className="operator-api-fields">
      {item.limits.map(({ label, description }) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{description}</dd>
        </div>
      ))}
    </dl>
  );
  if (compact) {
    return (
      <details className="operator-doc-disclosure">
        <summary>算子限制与存储要求</summary>
        {rows}
      </details>
    );
  }
  return (
    <section className="operator-subsection" id="operator-limits">
      <h3>算子限制</h3>
      {rows}
    </section>
  );
}
