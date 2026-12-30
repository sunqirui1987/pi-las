/** 在算子广场的工作台导航下装配只读开发文档。 */
import { ConsoleShell } from "../../../_components/console-shell";
import { OperatorDevelopmentGuide } from "../../../../features/operators/operator-development-guide";
import "../../operators.css";
import "./guide.css";

/** 独立教程使用固定路径，不占用任何算子的详情地址。 */
export default function OperatorDevelopmentPage() {
  return (
    <ConsoleShell active="operators">
      <OperatorDevelopmentGuide />
    </ConsoleShell>
  );
}
