/** 按清单顺序展示只读步骤，时间按钮定位到同一播放器。 */
import { ChevronRight } from "lucide-react";
import type {
  PreviewSample,
  WorkflowAnnotation,
} from "../../adapters/datasets/datasets";
import { annotationSummary } from "./annotation-summary";
import { clock } from "./episode-time";
import { objectValue, ObjectAnnotations } from "./object-annotations";
import { actionValue } from "./result-draft";

export function isDepth(entry: WorkflowAnnotation) {
  return (entry.operator_id || entry.field) === "las_video_depth";
}

type Step = {
  start: number;
  end: number;
  description: string;
  skill?: string;
  subtask?: string;
  subtask_start?: number;
};

function sopSteps(text: string): Step[] | undefined {
  try {
    const data = JSON.parse(text);
    if (
      Array.isArray(data?.segments) &&
      data.segments.every(
        (s: Step) =>
          typeof s?.description === "string" &&
          Number.isFinite(s.start) &&
          Number.isFinite(s.end),
      )
    )
      return data.segments;
  } catch {
    return;
  }
}

/** 每一步都可单独折叠，定位时间只改变播放器位置。 */
export function AnnotationReview({
  sample,
  depthID,
  toggleDepth,
  seek,
}: {
  sample: PreviewSample;
  depthID?: string;
  toggleDepth: (id: string) => void;
  seek: (seconds: number) => void;
}) {
  const steps = sample.annotations ?? [];
  return (
    <section className="dataset-steps" aria-label="步骤">
      {steps.map((entry, index) => {
        const depth = isDepth(entry);
        const number = index + 1;
        const sop =
          entry.kind === "sop" || entry.operator_id === "embodied_sop_timeline";
        const action = !sop && !depth ? actionValue(entry.text) : undefined;
        const segments = sop ? sopSteps(entry.text) : action?.segments;
        const objects =
          !depth && !segments ? objectValue(entry.text) : undefined;
        const summary =
          !depth && !segments && !objects
            ? annotationSummary(entry, entry.text)
            : undefined;
        const title = depth
          ? "深度图"
          : sop
            ? "候选 SOP"
            : action
              ? "动作时序"
              : objects
                ? "物品识别"
                : (summary?.title ?? entry.node);
        return (
          <details
            className="annotation-step"
            key={entry.id}
            open={index === 0}
          >
            <summary>
              <ChevronRight size={17} aria-hidden />
              <span className="annotation-order" aria-label={"步骤 " + number}>
                {String(number).padStart(2, "0")}
              </span>
              <strong>{title}</strong>
              {depth && (
                <span className="annotation-brief">
                  {depthID === entry.id ? "播放器中显示" : "已隐藏"}
                </span>
              )}
              {objects && (
                <span className="annotation-brief">
                  {objects.objects.reduce(
                    (n, group) => n + group.instances.length,
                    0,
                  )}{" "}
                  件物品
                </span>
              )}
              {summary?.brief && (
                <span className="annotation-brief">{summary.brief}</span>
              )}
              {segments && (
                <span className="annotation-brief">{segments.length} 段</span>
              )}
            </summary>
            <div className="annotation-answer">
              {entry.node !== title && (
                <p className="annotation-node">{entry.node}</p>
              )}
              {depth ? (
                <>
                  <p>伪彩深度图用颜色表示相对远近，与原片按时间同步。</p>
                  <button type="button" onClick={() => toggleDepth(entry.id)}>
                    {depthID === entry.id ? "隐藏深度图" : "显示深度图"}
                  </button>
                </>
              ) : objects ? (
                <ObjectAnnotations value={objects} seek={seek} />
              ) : segments ? (
                <>
                  {action && <p>{action.task_description}</p>}
                  {!segments.length && <p>暂无动作分段。</p>}
                  {segments.map((segment, i) => (
                    <div key={i} className="annotation-item">
                      <div className="review-row">
                        <strong>{segment.skill || "步骤 " + (i + 1)}</strong>
                        {Number.isFinite(segment.start) &&
                          Number.isFinite(segment.end) && (
                            <button
                              type="button"
                              className="annotation-time"
                              onClick={() => seek(segment.start)}
                            >
                              {clock(segment.start, true)} –{" "}
                              {clock(segment.end, true)}
                            </button>
                          )}
                      </div>
                      {segment.subtask && (
                        <p>
                          子任务指令 · {segment.subtask}
                          {segment.subtask_start != null &&
                            segment.subtask_start < segment.start && (
                              <button
                                type="button"
                                className="annotation-time"
                                onClick={() =>
                                  seek(segment.subtask_start ?? segment.start)
                                }
                              >
                                {clock(segment.subtask_start, true)} 生效
                              </button>
                            )}
                        </p>
                      )}
                      {segment.description && <p>{segment.description}</p>}
                    </div>
                  ))}
                </>
              ) : (
                (summary?.body ?? <pre>{entry.text || "无输出"}</pre>)
              )}
            </div>
          </details>
        );
      })}
    </section>
  );
}
