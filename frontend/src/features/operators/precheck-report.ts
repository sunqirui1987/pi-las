/** 提取预检报告中各组的官方统计与异常时间段，保留未识别数据供完整 JSON 查看。 */
import { jsonObject } from "./operator-json";

/** 列表缺失时不根据缺省值推断检查结论。 */
function entries(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

/** 使用原视频的秒数坐标，不把多段异常合成一段。 */
function intervals(value: unknown) {
  return entries(value).flatMap((entry) => {
    if (!Array.isArray(entry) || entry.length !== 2) {
      return [];
    }
    const [start, end] = entry;
    if (
      !Number.isFinite(start) ||
      !Number.isFinite(end) ||
      start < 0 ||
      end < start
    ) {
      return [];
    }
    return [start + "–" + end + " 秒"];
  });
}

/** 预设与自定义组分别统计，告警、待复核及不可评估项不混为执行错误。 */
export function precheckGroups(data: unknown) {
  const report = jsonObject(data);
  const groups = [
    ...entries(report?.preset_checks),
    ...entries(report?.custom_checks),
  ];
  return groups.flatMap((value) => {
    const group = jsonObject(value);
    const summary = jsonObject(group?.summary);
    const counts = [
      ["检查", summary?.total_count],
      ["通过", summary?.passed_count],
      ["告警", summary?.flagged_count],
      ["待复核", summary?.review_count],
      ["未评估", summary?.not_evaluated_count],
      ["错误", summary?.error_count],
    ].flatMap(([label, count]) => {
      if (typeof count !== "number" || !Number.isInteger(count) || count < 0) {
        return [];
      }
      return [label + " " + count];
    });
    const alerts = entries(group?.items).flatMap((entry) => {
      const item = jsonObject(entry);
      if (
        typeof item?.name !== "string" ||
        typeof item.status !== "string" ||
        item.status === "passed"
      ) {
        return [];
      }
      const name = item.name === "blackScreen" ? "黑屏" : item.name;
      const source = item.view_id ?? item.input_id;
      return [
        [
          typeof source === "string" ? source : "",
          name,
          item.status,
          ...intervals(item.interval_seconds),
        ]
          .filter(Boolean)
          .join(" · "),
      ];
    });
    if (!counts.length && !alerts.length) {
      return [];
    }
    return [
      {
        type: typeof group?.type === "string" ? group.type : "预检",
        counts,
        alerts,
      },
    ];
  });
}
