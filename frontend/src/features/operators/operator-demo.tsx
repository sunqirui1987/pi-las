/** 共用公开演示与算子限制，媒体来源仅取自随算子发布的样片。 */
import { useState, type ReactNode } from "react";
import {
  operatorPreview,
  type OperatorDetailData,
} from "../../adapters/operators/catalog";

/** 展示输入样片及相应的参考报告，预览失败时保留原片入口。 */
export function OperatorDemo({
  item,
  children,
}: {
  item: OperatorDetailData;
  children?: ReactNode;
}) {
  const [failed, setFailed] = useState(false);
  const clip = operatorPreview(item);
  if (!clip) {
    return children ?? null;
  }
  return (
    <>
      <div className="operator-comparison">
        <figure>
          <figcaption>
            <strong>输入视频</strong>
            <a
              href={clip.original}
              target="_blank"
              rel="noreferrer"
              aria-label="输入视频原片"
            >
              查看原片 ↗
            </a>
          </figcaption>
          <video
            aria-label="输入样片"
            src={clip.preview}
            poster={clip.poster}
            controls
            playsInline
            muted
            preload="none"
            onError={() => setFailed(true)}
            onLoadedData={() => setFailed(false)}
          />
        </figure>
        {children}
      </div>
      {failed && <p role="alert">预览加载失败，请查看原片。</p>}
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
