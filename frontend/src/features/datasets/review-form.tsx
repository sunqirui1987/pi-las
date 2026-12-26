/** 展示单批派生证据，只允许人工复核达标录制。 */
import { useState } from "react";
import type { Release, Review } from "../../adapters/datasets/release";

/** 每个修订独立维护选择，不预选通过，也不允许覆盖自动拦截。 */
export function ReviewForm({
  view,
  busy,
  onSubmit,
}: {
  view: Release;
  busy: boolean;
  onSubmit: (form: Review) => void;
}) {
  const [choices, setChoices] = useState<Record<number, string>>({});
  const { plan, candidate, revision } = view;
  if (!plan || !candidate?.length || !revision) {
    return null;
  }
  const pending = candidate.filter(
    (ep) => ep.eligible && !choices[ep.index],
  ).length;
  const accepted = candidate.filter(
    (ep) => ep.eligible && choices[ep.index] === "ACCEPT",
  ).length;
  return (
    <div className="review-form">
      {plan.faces && (
        <p>
          正脸检测可能漏检，抽帧不能代表整段视频。请确认画面可用且符合隐私要求。
        </p>
      )}
      {candidate.map((ep) => (
        <article key={ep.index}>
          <div className="dataset-actions">
            <strong>Episode {ep.index}</strong>
            <span>
              {ep.frames} 帧 · 亮度 {ep.brightness.toFixed(2)} · 动作均方根{" "}
              {ep.action_rms.toFixed(4)}
            </span>
            {!ep.eligible ? (
              <strong>自动拦截</strong>
            ) : (
              <select
                aria-label={"Episode " + ep.index + " 验收"}
                disabled={busy}
                value={choices[ep.index] ?? ""}
                onChange={(e) =>
                  setChoices({ ...choices, [ep.index]: e.target.value })
                }
              >
                <option value="">请选择结论</option>
                <option value="ACCEPT">通过</option>
                <option value="REJECT">退回</option>
              </select>
            )}
          </div>
          <p className="muted">{ep.camera}</p>
          <div className="review-frames">
            {ep.images.map((image) => (
              <figure key={image.frame}>
                <img
                  loading="lazy"
                  alt={"抽样帧 " + image.frame}
                  src={"data:image/jpeg;base64," + image.jpeg}
                />
                <figcaption>第 {image.frame} 帧</figcaption>
              </figure>
            ))}
          </div>
        </article>
      ))}
      <div className="dataset-actions">
        <span>
          待选 {pending} · 通过 {accepted} / {candidate.length}
        </span>
        <button
          className="primary"
          disabled={busy || pending > 0}
          onClick={() =>
            onSubmit({
              revision,
              action: "REVIEW",
              decisions: candidate.map((ep) =>
                ep.eligible && choices[ep.index] === "ACCEPT"
                  ? "ACCEPT"
                  : "REJECT",
              ),
            })
          }
        >
          {!pending && !accepted ? "全部退回并终止" : "提交验收"}
        </button>
      </div>
    </div>
  );
}
