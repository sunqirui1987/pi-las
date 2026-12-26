import { ApiKeys } from "../../features/api-keys/api-keys";
import { ConsoleShell } from "../_components/console-shell";

/** 在工作台侧栏下装配管理员专用的 API Key 页面。 */
export default function ApiKeysPage() {
  return (
    <ConsoleShell active="api-keys">
      <ApiKeys />
    </ConsoleShell>
  );
}
