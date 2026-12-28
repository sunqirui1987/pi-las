/** 装配共享工作台的算子广场。 */
import { ConsoleShell } from "../_components/console-shell";
import { OperatorList } from "../../features/operators/operator-list";
import "./operators.css";

/** 算子广场只展示平台目录。 */
export default function OperatorsPage() {
  return (
    <ConsoleShell active="operators">
      <OperatorList />
    </ConsoleShell>
  );
}
