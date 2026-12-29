/** 按算子定义展示 PI-LAS 的异步调用协议。 */
import { ChevronDown, ChevronRight } from "lucide-react";
import Link from "next/link";
import { useId, useState } from "react";
import {
  operatorExample,
  operatorSubmitExample,
  type OperatorDetailData,
} from "../../adapters/operators/catalog";
import { OperatorExampleSelect } from "./operator-example-select";
import { OperatorDemo, OperatorLimits } from "./operator-demo";
import { OperatorReport } from "./operator-report";
import { OperatorCode } from "./operator-code";
import { formatJSON, jsonObject } from "./operator-json";

/** 文档内两个操作共用算子 ID，只有 Submit 发送业务输入。 */
type ApiOperation = "submit" | "poll";

/** 参数表一行，业务字段折叠在所属的 data 下。 */
type Parameter = {
  name: string;
  type: string;
  required: boolean;
  example?: unknown;
  description: string;
  fields?: Parameter[];
};

/** 占位任务号符合回执格式，查询前须用实际编号替换。 */
const exampleTaskID = "task_00000000000000000000000000000000";

/** 常见 HTTP 错误与受理后的任务失败分开呈现。 */
const errors = [
  [400, "INVALID_INPUT", "JSON、参数或请求头不符合契约。"],
  [401, "UNAUTHENTICATED", "缺少有效的 Bearer 服务令牌。"],
  [403, "FORBIDDEN", "当前调用方无权执行该操作。"],
  [
    403,
    "NO_ALLOWED_ROUTE",
    "没有可用的执行路径。请联系管理员检查算子的运行配置及模型连接。",
  ],
  [404, "NOT_FOUND", "当前调用方无法访问算子或回执。"],
  [409, "CONFLICT", "同一幂等键已用于不同的 Submit 请求。"],
] as const;

/** 用算子声明的类型和参数组织请求表。 */
function parameters(
  item: OperatorDetailData,
  operation: ApiOperation,
): Parameter[] {
  const id = {
    name: "operator_id",
    type: "string",
    required: true,
    example: item.operator_id,
    description: "算子 ID。",
  };
  if (operation === "poll") {
    return [
      id,
      {
        name: "task_id",
        type: "string",
        required: true,
        example: exampleTaskID,
        description: "Submit 返回的 metadata.task_id。",
      },
    ];
  }
  const sample = jsonObject(item.example_input);
  const fields = item.parameters?.map((field) => ({
    ...field,
    required: Boolean(field.required),
    example: sample?.[field.name],
  }));
  return [
    id,
    {
      name: "data",
      type: item.input_type,
      required: true,
      example: fields?.length ? undefined : item.example_input,
      description: item.input_hint ?? "算子的业务输入。",
      fields,
    },
  ];
}

/** 对公开 JSON 做 shell 引用，保留正文里的单引号。 */
function shellLiteral(value: string) {
  return "'" + value.replaceAll("'", "'\\''") + "'";
}

/** cURL 只引用部署地址和环境变量；Poll 使用原回执编号。 */
function curlExample(
  path: string,
  operation: ApiOperation,
  body: Record<string, unknown>,
) {
  const headers = [
    'curl --fail-with-body -sS -X POST "$PILAS_BASE_URL' + path + '"',
    '  -H "Authorization: Bearer $PILAS_API_KEY"',
    "  -H 'Content-Type: application/json'",
  ];
  if (operation === "submit") {
    headers.push(
      '  -H "Idempotency-Key: $PILAS_IDEMPOTENCY_KEY"',
      "  --data-binary " + shellLiteral(formatJSON(body)),
    );
    return headers.join(" \\\n");
  }
  const filter =
    "{operator_id:" + JSON.stringify(body.operator_id) + ",task_id:$task}";
  headers.push("  --data-binary @-");
  return (
    'jq -n --arg task "$PILAS_TASK_ID" ' +
    shellLiteral(filter) +
    " |\n  " +
    headers.join(" \\\n")
  );
}

/** 包络字段与真实回执一致，成功查询才展示业务 data。 */
function responseExample(item: OperatorDetailData, submit: boolean) {
  const completed = !submit && item.example_output !== undefined;
  return {
    metadata: {
      task_id: exampleTaskID,
      task_status: completed ? "COMPLETED" : "PENDING",
      business_code: "0",
      error_msg: "",
      submit_time: "2026-01-01T08:00:00Z",
      ...(completed ? { end_time: "2026-01-01T08:00:01Z" } : {}),
    },
    ...(completed ? { data: item.example_output } : {}),
  };
}

/** 对象参数默认折叠，展开时以缩进标明字段属于 data。 */
function ParameterTable({ rows }: { rows: Parameter[] }) {
  const fieldsID = useId();
  const [expanded, setExpanded] = useState(false);
  const fields = rows.find((row) => row.fields?.length)?.fields ?? [];
  const Chevron = expanded ? ChevronDown : ChevronRight;

  /** 共用列内容，只有包含子字段的顶层参数可展开。 */
  function renderRow(row: Parameter, nested = false) {
    return (
      <tr
        key={row.name}
        className={nested ? "operator-field-child" : undefined}
      >
        <th scope="row">
          {row.fields?.length ? (
            <button
              className="operator-field-toggle"
              type="button"
              aria-expanded={expanded}
              aria-controls={fieldsID}
              aria-label="data 子字段"
              onClick={() => setExpanded((value) => !value)}
            >
              <Chevron size={15} aria-hidden />
              <code>{row.name}</code>
              <span>{row.fields.length}</span>
            </button>
          ) : (
            <code>{row.name}</code>
          )}
        </th>
        <td>{row.type}</td>
        <td>{row.required ? "是" : "否"}</td>
        <td>
          <code>
            {row.example === undefined ? "—" : JSON.stringify(row.example)}
          </code>
        </td>
        <td>{row.description || "—"}</td>
      </tr>
    );
  }

  return (
    <div
      className="table-scroll operator-table"
      tabIndex={0}
      role="region"
      aria-label="请求参数表"
    >
      <table className="collection-table operator-parameter-table">
        <thead>
          <tr>
            <th scope="col">参数</th>
            <th scope="col">类型</th>
            <th scope="col">必填</th>
            <th scope="col">示例值</th>
            <th scope="col">说明</th>
          </tr>
        </thead>
        <tbody>{rows.map((row) => renderRow(row))}</tbody>
        {fields.length > 0 && (
          <tbody id={fieldsID} hidden={!expanded}>
            {fields.map((row) => renderRow(row, true))}
          </tbody>
        )}
      </table>
    </div>
  );
}

/** 使用同一个示例正文渲染请求、命令和参数，文档浏览不提交任务。 */
export function OperatorApiGuide({
  item: definition,
  admin,
  visible,
}: {
  item: OperatorDetailData;
  admin: boolean;
  visible: boolean;
}) {
  const [template, setTemplate] = useState(0);
  const item = operatorExample(definition, template);
  const [operation, setOperation] = useState<ApiOperation>("submit");
  const submit = operation === "submit";
  const title = submit ? "Submit" : "Poll";
  const path = "/v1/operators/" + operation;
  const body = submit
    ? operatorSubmitExample(item)
    : {
        operator_id: item.operator_id,
        task_id: exampleTaskID,
      };
  const environment = [
    'export PILAS_BASE_URL="https://pilas.example.com"',
    'export PILAS_API_KEY="YOUR_SERVICE_TOKEN"',
  ].join("\n");
  const operationEnvironment = submit
    ? 'export PILAS_IDEMPOTENCY_KEY="$(uuidgen)"'
    : 'export PILAS_TASK_ID="' + exampleTaskID + '"';
  return (
    <section className="operator-api" aria-label="接口文档">
      <div className="operator-panel-heading">
        <h2>REST API 接入</h2>
        <p>{item.description}</p>
      </div>
      <OperatorExampleSelect
        examples={item.test_examples}
        value={template}
        onSelect={setTemplate}
      />
      {visible && (item.video_demo || item.result_view) && (
        <section
          className="operator-subsection"
          id="video-comparison"
          aria-labelledby="comparison-title"
        >
          <h3 id="comparison-title">效果展示</h3>
          <OperatorDemo item={item}>
            {!item.video_demo?.after && item.result_view && (
              <div className="operator-demo-report">
                <strong>参考结果</strong>
                <OperatorReport
                  view={item.result_view}
                  data={item.example_output}
                />
                <a href="#api-response" onClick={() => setOperation("poll")}>
                  查看 Poll 返回示例 ↓
                </a>
              </div>
            )}
          </OperatorDemo>
        </section>
      )}
      <OperatorLimits item={item} />
      <div className="operator-api-operation">
        <div className="operator-api-switch" role="group" aria-label="API 操作">
          <button
            type="button"
            aria-pressed={submit}
            onClick={() => setOperation("submit")}
          >
            Submit <span>提交任务</span>
          </button>
          <button
            type="button"
            aria-pressed={!submit}
            onClick={() => setOperation("poll")}
          >
            Poll <span>查询结果</span>
          </button>
        </div>
        <div className="operator-endpoint">
          <span>POST</span>
          <code>{path}</code>
        </div>
        <p>
          {submit
            ? "HTTP 202 表示任务已受理。保存 metadata.task_id，再调用 Poll。"
            : "HTTP 200 表示已查到回执。请读取 metadata.task_status 判断任务是否完成。"}
        </p>
      </div>
      {body && (
        <section className="operator-subsection" id="api-request">
          <h3>请求正文</h3>
          <OperatorCode
            key={operation + template}
            language="请求正文 · JSON"
            label={"复制 " + title + " 请求 JSON"}
            code={formatJSON(body)}
          />
          {submit && (item.input_hint || item.example_model_field) && (
            <p>
              {item.input_hint}
              {item.example_model_field && (
                <>
                  调用前，请在 <code>{item.example_model_field}</code>{" "}
                  中填入可用的模型 ID。
                </>
              )}
            </p>
          )}
        </section>
      )}
      <section className="operator-subsection" id="api-parameters">
        <h3>请求参数</h3>
        {submit && (
          <p>
            正文中的 <code>data</code> 是算子的业务输入，上限 512 KiB。
          </p>
        )}
        <ParameterTable
          key={operation + template}
          rows={parameters(item, operation)}
        />
      </section>
      <details className="operator-doc-disclosure" id="api-auth">
        <summary>鉴权与请求头</summary>
        <section className="operator-subsection" id="api-setup">
          <h3>接入准备</h3>
          {item.setup_hint && <p>{item.setup_hint}</p>}
          <p>
            将网关地址设为实际 API 服务地址，不带末尾斜杠。
            {admin ? (
              <>
                在 <Link href="/api-keys">API Keys</Link> 签发服务令牌。
              </>
            ) : (
              "向管理员获取服务令牌。"
            )}
          </p>
          <OperatorCode
            language="Bash · 通用环境变量"
            label="复制通用环境变量"
            code={environment}
          />
        </section>
        <section className="operator-subsection" id="api-headers">
          <h3>请求头</h3>
          <dl className="operator-api-fields">
            <div>
              <dt>
                <code>Authorization</code>
              </dt>
              <dd>
                <code>Bearer &lt;服务令牌&gt;</code>
                {!submit && "，使用 Submit 时的令牌。"}
              </dd>
            </div>
            <div>
              <dt>
                <code>Content-Type</code>
              </dt>
              <dd>
                <code>application/json</code>
              </dd>
            </div>
            {submit && (
              <div>
                <dt>
                  <code>Idempotency-Key</code>
                </dt>
                <dd>
                  每次新提交使用新键（最多 128
                  字节）。未确认受理时，用原键和原正文重试；24
                  小时内同键同参返回原回执，同键异参返回 HTTP 409。
                </dd>
              </div>
            )}
          </dl>
        </section>
      </details>
      <details className="operator-doc-disclosure" id="api-example">
        <summary>cURL 调用示例</summary>
        {body && (
          <p>
            {submit
              ? "新任务先用 uuidgen 生成幂等键，再执行 cURL。未确认受理时，使用原幂等键与原正文重试。"
              : "将 PILAS_TASK_ID 替换为 Submit 返回的 metadata.task_id，再执行 cURL。示例使用 jq 生成请求正文。"}
          </p>
        )}
        {body ? (
          <div className="operator-api-code-list" key={operation + template}>
            <OperatorCode
              language="Bash · 当前操作环境变量"
              label={"复制 " + title + " 环境变量"}
              code={operationEnvironment}
            />
            <OperatorCode
              language="Bash · cURL"
              label={"复制 " + title + " cURL"}
              code={curlExample(path, operation, body)}
            />
          </div>
        ) : (
          <p>请根据参数表编写正文。</p>
        )}
      </details>
      <section className="operator-subsection" id="api-response">
        <h3>返回说明 · HTTP {submit ? "202" : "200"}</h3>
        {submit ? (
          <p>下面是初次受理的回执。收到任务号后只需查询原任务。</p>
        ) : (
          <ul className="operator-api-states">
            <li>
              <code>PENDING</code> / <code>RUNNING</code>：隔数秒继续查询。
            </li>
            <li>
              <code>COMPLETED</code>：读取 <code>data</code>，格式见下方示例。
            </li>
            <li>
              <code>FAILED</code> / <code>TIMEOUT</code>
              ：结束查询，从回执读取失败原因。
            </li>
          </ul>
        )}
        {!submit && item.output_hint && <p>{item.output_hint}</p>}
        <OperatorCode
          key={operation + template}
          language="返回 JSON 示例"
          label={"复制 " + title + " 返回 JSON"}
          code={formatJSON(responseExample(item, submit))}
        />
      </section>
      <section className="operator-subsection" id="api-errors">
        <h3>常见错误码</h3>
        <div
          className="table-scroll operator-table"
          tabIndex={0}
          role="region"
          aria-label="HTTP 错误码表"
        >
          <table className="collection-table">
            <thead>
              <tr>
                <th scope="col">HTTP</th>
                <th scope="col">错误码</th>
                <th scope="col">说明</th>
              </tr>
            </thead>
            <tbody>
              {errors
                .filter(
                  ([status, code]) =>
                    submit || (status !== 409 && code !== "NO_ALLOWED_ROUTE"),
                )
                .map(([status, code, description]) => (
                  <tr key={code}>
                    <td>{status}</td>
                    <td>
                      <code>{code}</code>
                    </td>
                    <td>{description}</td>
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
        {!submit && (
          <p>
            已受理任务的失败原因见回执中的 <code>metadata.business_code</code>{" "}
            和 <code>metadata.error_msg</code>。
            <code>MODEL_RESULT_UNKNOWN</code>{" "}
            表示外发结果未确认，平台不会自动重发。
          </p>
        )}
      </section>
    </section>
  );
}
