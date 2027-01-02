/** 预检和质检的只读摘要，用于折叠标题和步骤正文。 */
import type { WorkflowAnnotation } from "../../adapters/datasets/datasets";

const labels = new Map(
  Object.entries({
    video_basic_v2: "基础画质",
    blackScreen: "黑屏",
    whiteScreen: "白屏",
    solidColor: "纯色画面",
    underexposure: "曝光不足",
    overexposure: "过曝",
    opticalDegradation: "光学退化",
    videoFlicker: "闪烁",
    videoFreeze: "冻结",
    videoIntegrity: "视频完整性",
    videoShake: "抖动",
    padding: "画面填充",
    localBlur: "局部模糊",
    passed: "通过",
    flagged: "发现异常",
    review: "待复核",
    error: "检查失败",
    not_evaluated: "未评估",
    PASS: "通过",
    REJECT: "不通过",
    REVIEW: "待复核",
    total_segments: "总段数",
    passed_segments: "通过",
    rejected_segments: "不通过",
    review_segments: "待复核",
    pass_rate: "通过率",
    missing_split_segments: "缺少分段",
    total_count: "检查项",
    passed_count: "通过",
    flagged_count: "发现异常",
    review_count: "待复核",
    error_count: "检查失败",
    not_evaluated_count: "未评估",
  }),
);

function label(value: string) {
  return labels.get(value) ?? value;
}

function metrics(values: unknown) {
  if (!values || typeof values !== "object" || Array.isArray(values))
    return null;
  const fields = Object.entries(values).filter(
    ([, value]) => typeof value === "number" && Number.isFinite(value),
  );
  if (!fields.length) return null;
  return (
    <dl className="annotation-metrics">
      {fields.map(([key, value]) => (
        <div key={key}>
          <dt>{label(key)}</dt>
          <dd>
            {key === "pass_rate"
              ? Intl.NumberFormat("zh-CN", {
                  style: "percent",
                  maximumFractionDigits: 2,
                }).format(value)
              : value}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** 当前版本按算子识别，旧版记录兼容投影字段名。未知结构保留原文。 */
export function annotationSummary(entry: WorkflowAnnotation, text: string) {
  const operator = entry.operator_id || entry.field;
  if (
    !["las_embodied_precheck", "embodied_annotation_quality_check"].includes(
      operator,
    )
  )
    return;
  try {
    const data = JSON.parse(text);
    if (
      operator === "las_embodied_precheck" &&
      Array.isArray(data?.preset_checks) &&
      data.preset_checks.length
    ) {
      const checks = data.preset_checks.map(
        (
          check: {
            type: string;
            summary: unknown;
            items?: { name: string; status: string }[];
          },
          index: number,
        ) => {
          if (
            typeof check.type !== "string" ||
            !Array.isArray(check.items ?? []) ||
            check.items?.some(
              (item) =>
                typeof item?.name !== "string" ||
                typeof item?.status !== "string",
            )
          )
            return null;
          return (
            <section className="annotation-item" key={index}>
              <strong>{label(check.type)}</strong>
              {metrics(check.summary)}
              <dl className="annotation-checks">
                {check.items?.map((item, i) => (
                  <div key={i}>
                    <dt>{label(item.name)}</dt>
                    <dd data-passed={item.status === "passed"}>
                      {label(item.status)}
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
          );
        },
      );
      if (checks.every(Boolean)) {
        const summary =
          data.preset_checks.length === 1
            ? data.preset_checks[0].summary
            : undefined;
        const brief =
          Number.isSafeInteger(summary?.passed_count) &&
          Number.isSafeInteger(summary?.total_count)
            ? summary.passed_count + " / " + summary.total_count + " 项通过"
            : undefined;
        return { title: "画面预检", brief, body: checks };
      }
    }
    if (
      operator === "embodied_annotation_quality_check" &&
      typeof data?.verdict === "string"
    ) {
      return {
        title: "标注质检",
        brief: label(data.verdict),
        body: (
          <div className="annotation-item">
            <strong>质检结论 · {label(data.verdict)}</strong>
            {metrics(data.metrics)}
          </div>
        ),
      };
    }
  } catch {
    return;
  }
}
