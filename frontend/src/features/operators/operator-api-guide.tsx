/** 展示客户算子运行协议，不发请求，也不暴露管理员配置。 */
import { Code2, KeyRound } from "lucide-react";
import Link from "next/link";
import {
  operatorVersionPath,
  type Operator,
} from "../../adapters/operators/catalog";
import { OperatorCode } from "./operator-code";

/** 展示固定算子版本的运行提交、状态查询和统一 API Key。 */
export function OperatorApiGuide({ item }: { item: Operator }) {
  const submitPath =
    "/v1" + operatorVersionPath(item.operator_id, item.version) + "/runs";
  const submit = [
    'curl -X POST "$PI_LAS_API_ORIGIN' + submitPath + '"',
    '  -H "Authorization: Bearer $PI_LAS_API_KEY"',
    '  -H "Content-Type: application/json"',
    '  -H "Idempotency-Key: $OPERATOR_RUN_KEY"',
    "  --data '" +
      JSON.stringify({
        dataset_id: "ds_input",
        target_dataset_id: "ds_output",
        ...(item.external_data ? { confirm_external: true } : {}),
      }) +
      "'",
  ].join(" \\n");
  const query = [
    'curl "$PI_LAS_API_ORIGIN/v1/runs/$RUN_ID"',
    '  -H "Authorization: Bearer $PI_LAS_API_KEY"',
  ].join(" \\n");

  return (
    <section
      id="operator-api"
      className="operator-section-doc operator-api"
      aria-labelledby="operator-api-title"
    >
      <h2 id="operator-api-title">
        <Code2 size={18} aria-hidden /> REST API 接入
      </h2>
      <div className="operator-endpoint">
        <span>POST</span>
        <code>{submitPath}</code>
      </div>
      <p>
        使用固定算子版本处理一个真实 LeRobot V3
        数据集，并写入已授权的目标数据集。 受理后返回 <code>run_id</code>
        ，再通过统一运行查询接口读取状态和结果。可用 <code>parameters</code>
        传入上述参数。
      </p>
      <div className="operator-auth-note">
        <KeyRound size={17} aria-hidden />
        <div>
          <strong>客户 API Key</strong>
          <p>
            在<Link href="/api-keys">API Keys</Link>中生成客户
            Key。算子运行和工作流运行使用同一类 Key，
            无需为读取、测试或运行分别选择权限。
          </p>
        </div>
      </div>
      <div className="operator-subsection">
        <h3>提交运行</h3>
        <OperatorCode language="Bash" code={submit} label="复制算子运行示例" />
      </div>
      <div className="operator-subsection">
        <h3>查询运行</h3>
        <div className="operator-endpoint">
          <span>GET</span>
          <code>/v1/runs/{"{run_id}"}</code>
        </div>
        <OperatorCode language="Bash" code={query} label="复制运行查询示例" />
      </div>
      <div className="operator-subsection">
        <h3>运行状态</h3>
        <p>
          返回 <code>QUEUED</code>、<code>RUNNING</code>、<code>SUCCEEDED</code>{" "}
          或 <code>FAILED</code>。 成功时 <code>output</code>{" "}
          包含结果数据集和快照引用。
        </p>
      </div>
    </section>
  );
}
