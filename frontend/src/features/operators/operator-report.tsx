/** 从演示或任务业务数据展示检查结论，执行状态由回执组件单独呈现。 */
import type { ResultView } from "../../adapters/operators/catalog";
import { jsonObject } from "./operator-json";
import { precheckGroups } from "./precheck-report";
import { QualityReport } from "./quality-report";

/** 各组使用自身的业务统计，完整检查项仍保留在 JSON 中。 */
export function OperatorReport({
  view,
  data,
}: {
  view?: ResultView;
  data: unknown;
}) {
  if (view === "privacy") {
    const output = jsonObject(data);
    if (typeof output?.result_json !== "string") {
      return null;
    }
    return (
      <p role="status">
        <strong>
          {output.output_tos_path === null
            ? "仅检测 · 已生成 JSON"
            : "已生成打码 MP4 和检测 JSON"}
        </strong>
        <br />
        请按下方路径从火山 TOS 读取文件。需要保存在七牛云时，请另行转存。
      </p>
    );
  }
  if (view === "annotation_quality") {
    return <QualityReport data={data} />;
  }
  if (view !== "precheck") {
    return null;
  }
  return precheckGroups(data).map(({ type, counts, alerts }, index) => (
    <div className="operator-precheck-group" key={index}>
      <code>{type}</code>
      {counts.length > 0 && <p>{counts.join(" · ")}</p>}
      {alerts.length > 0 && (
        <ul>
          {alerts.map((alert, position) => (
            <li key={position}>{alert}</li>
          ))}
        </ul>
      )}
    </div>
  ));
}
