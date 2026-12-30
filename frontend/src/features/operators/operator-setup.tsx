/** 根据目录返回的缺失连接引导配置，不读取任何管理员配置接口。 */
import { ArrowUpRight, Plug, RefreshCw } from "lucide-react";
import Link from "next/link";
import type {
  MissingConnection,
  OperatorSummary,
} from "../../adapters/operators/catalog";
import { useAccount } from "../accounts/session-boundary";

const connections = {
  model: { name: "大模型", path: "/admin/model-connection" },
  las: { name: "火山数据湖", path: "/admin/las-connection" },
};

/** 在卡片和详情使用一致的连接名称。 */
export function connectionName(kind: MissingConnection) {
  return connections[kind].name;
}

/** 按缺失项汇总引导，保留只读文档，成员不显示无权限的设置入口。 */
export function OperatorSetup({
  items,
  refresh,
  detail = false,
}: {
  items: OperatorSummary[];
  /** 手动复核最新的工作台配置，不提交任务。 */
  refresh: () => void;
  detail?: boolean;
}) {
  const admin = useAccount().role === "platform_admin";
  const missing = new Map<MissingConnection, number>();
  for (const item of items) {
    const kind = item.missing_connection;
    if (kind) {
      missing.set(kind, (missing.get(kind) ?? 0) + 1);
    }
  }
  if (!missing.size) {
    return null;
  }
  const names = Array.from(missing.keys(), connectionName).join("、");
  const counts = Array.from(
    missing,
    ([kind, count]) => connectionName(kind) + "（" + count + "）",
  ).join(" · ");
  const guidance = admin
    ? "配置连接后即可运行相关算子"
    : "请联系平台管理员配置连接";
  return (
    <aside className="operator-setup" aria-label="运行配置提示">
      <Plug size={19} aria-hidden />
      <div className="operator-setup-copy">
        <strong>{detail ? names + "尚未配置" : guidance}</strong>
        <p>
          {detail && !admin && "请联系平台管理员配置" + names + "。"}
          {detail ? "仍可查看 API 文档、示例和已有回执。" : counts}
        </p>
      </div>
      <div className="operator-setup-actions">
        {admin &&
          Array.from(missing.keys(), (kind) => (
            <Link
              key={kind}
              href={connections[kind].path}
              target={detail ? "_blank" : undefined}
              rel={detail ? "noopener" : undefined}
              title={detail ? "在新标签页配置，返回此页后自动检查" : undefined}
            >
              配置{connectionName(kind)} <ArrowUpRight size={15} aria-hidden />
            </Link>
          ))}
        <button
          type="button"
          onClick={refresh}
          aria-label="重新检查连接"
          title="重新检查连接"
        >
          <RefreshCw size={15} aria-hidden />
        </button>
      </div>
    </aside>
  );
}
