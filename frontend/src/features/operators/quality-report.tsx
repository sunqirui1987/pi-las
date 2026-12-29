/** 质检结果只展示回执中的证据，保留本地规则和 Seed 复核各自的来源。 */
import { jsonObject } from "./operator-json";

/** 使用固定标签，避免把需人工复核的片段当作通过。 */
const outcomes = new Map([
  ["PASS", "通过"],
  ["REJECT", "未通过"],
  ["REVIEW", "待复核"],
]);

/** 机器码仍保留在下方原始 JSON，常见问题在证据旁用中文说明。 */
const issues = new Map([
  ["annotation_integrity", "标注完整性"],
  ["boundary_start", "开始边界"],
  ["boundary_end", "结束边界"],
  ["missing_split", "漏切"],
  ["extra_split", "多切"],
  ["overlap_or_gap", "重叠或乱序"],
  ["contiguous_timeline", "时间空隙"],
  ["action_correctness", "动作不符"],
  ["object_correctness", "对象不符"],
  ["tool_correctness", "工具不符"],
  ["agent_correctness", "执行主体不符"],
  ["task_goal_consistency", "目标不符"],
  ["video_annotation_alignment", "视频与标注不一致"],
]);

/** 一个审核单元只使用服务端绑定的原视频秒数和片段标识。 */
function Evidence({ value }: { value: unknown }) {
  const row = jsonObject(value);
  if (!row || typeof row.verdict !== "string") {
    return null;
  }
  const findings: unknown[] = Array.isArray(row.issues) ? row.issues : [];
  const label = typeof row.segment_id === "string" ? row.segment_id : "";
  return (
    <li>
      <strong>
        {label}{" "}
        {typeof row.start === "number" && typeof row.end === "number" && (
          <>
            {row.start}–{row.end} 秒 ·{" "}
          </>
        )}
        {outcomes.get(row.verdict)}
      </strong>
      {typeof row.evidence === "string" && <p>Seed 观察 · {row.evidence}</p>}
      {findings.map((raw, index) => {
        const issue = jsonObject(raw);
        if (typeof issue?.issue_type !== "string") {
          return null;
        }
        return (
          <p key={index}>
            <strong>
              {issue.source === "local" ? "本地规则" : "Seed"} ·{" "}
              {issues.get(issue.issue_type) ?? issue.issue_type}
            </strong>{" "}
            {typeof issue.suggestion === "string" && issue.suggestion}
          </p>
        );
      })}
    </li>
  );
}

/** 统计直接取自业务报告，避免在页面重复计算判定和通过率。 */
export function QualityReport({ data }: { data: unknown }) {
  const result = jsonObject(jsonObject(data)?.result);
  if (!result) {
    return null;
  }
  const verdict =
    typeof result.verdict === "string"
      ? outcomes.get(result.verdict)
      : undefined;
  const metrics = jsonObject(result.metrics);
  const batch = jsonObject(result.batch_report);
  const pose = jsonObject(result.hand_pose_summary);
  const rate = metrics?.pass_rate ?? batch?.pass_rate;
  const rows: unknown[] = Array.isArray(result.segment_results)
    ? result.segment_results
    : [result.video_result];
  return (
    <section className="quality-report" aria-label="质检报告">
      <div role="status">
        {verdict && <strong>质检{verdict}</strong>}
        {typeof metrics?.total_segments === "number" &&
          typeof metrics.rejected_segments === "number" && (
            <>
              {" "}
              · 共 {metrics.total_segments} 段，{metrics.rejected_segments}{" "}
              段未通过
            </>
          )}
        {typeof metrics?.review_segments === "number" &&
          metrics.review_segments > 0 && (
            <>，{metrics.review_segments} 段待复核</>
          )}
        {typeof batch?.total_cases === "number" && (
          <strong>共 {batch.total_cases} 条案例</strong>
        )}
        {typeof pose?.tracks === "number" && Array.isArray(pose.gaps) && (
          <strong>
            {pose.tracks} 条轨迹 · {pose.gaps.length} 个缺帧区间
          </strong>
        )}
        {typeof rate === "number" && (
          <>
            {" "}
            · 通过率{" "}
            {new Intl.NumberFormat("zh-CN", {
              style: "percent",
              maximumFractionDigits: 1,
            }).format(rate)}
          </>
        )}
      </div>
      {typeof result.summary === "string" && <p>{result.summary}</p>}
      {result.evidence_status === "insufficient" &&
        result.verdict !== "REVIEW" && <p>部分证据不足，请人工复核。</p>}
      {verdict && (
        <ol>
          {rows.map((row, i) => (
            <Evidence value={row} key={i} />
          ))}
        </ol>
      )}
    </section>
  );
}
