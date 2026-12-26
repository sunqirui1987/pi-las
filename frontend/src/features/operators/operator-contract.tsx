/** 将公开端口和参数声明整理为详情页文档，不推断运行结果。 */
import { ArrowRight, Braces, Layers3 } from "lucide-react";
import type { Operator, Port } from "../../adapters/operators/catalog";
import { portLabel } from "./port-labels";

/** 详情首屏快速查看输入和输出类型，字段约束在下方表格中说明。 */
export function OperatorFlow({ item }: { item: Operator }) {
  return (
    <div className="operator-flow">
      <PortSummary title="输入" ports={item.inputs} />
      <ArrowRight size={21} aria-hidden />
      <PortSummary title="输出" ports={item.outputs} />
    </div>
  );
}

/** 单侧端口概览支持无输入或无输出的内置节点。 */
function PortSummary({
  title,
  ports,
}: {
  title: string;
  ports: Record<string, Port>;
}) {
  const types = Array.from(
    new Set(Object.values(ports).map((port) => portLabel(port.data_type))),
  );
  return (
    <div>
      <h3>{title}</h3>
      <p>{types.length ? types.join(" / ") : "无端口"}</p>
    </div>
  );
}

/** 使用准确的类型、粒度、必填和字段信息说明可连线的端口。 */
export function OperatorPorts({ item }: { item: Operator }) {
  return (
    <section
      id="operator-ports"
      className="operator-section-doc"
      aria-labelledby="operator-ports-title"
    >
      <h2 id="operator-ports-title">
        <Layers3 size={18} aria-hidden /> 输入与输出
      </h2>
      <PortTable title="输入端口" ports={item.inputs} />
      <PortTable title="输出端口" ports={item.outputs} />
    </section>
  );
}

/** 只有存在公开端口时才显示对应表格，窄屏允许键盘滚动。 */
function PortTable({
  title,
  ports,
}: {
  title: string;
  ports: Record<string, Port>;
}) {
  const entries = Object.entries(ports);
  return (
    <div className="operator-subsection">
      <h3>{title}</h3>
      {entries.length === 0 ? (
        <p className="muted">无端口</p>
      ) : (
        <div
          className="table-scroll operator-table"
          role="region"
          aria-label={title + "表格区域"}
          tabIndex={0}
        >
          <table className="collection-table" aria-label={title}>
            <thead>
              <tr>
                <th scope="col">端口</th>
                <th scope="col">数据类型</th>
                <th scope="col">粒度</th>
                <th scope="col">必填</th>
                <th scope="col">字段</th>
              </tr>
            </thead>
            <tbody>
              {entries.map(([name, port]) => (
                <tr key={name}>
                  <td>
                    <code>{name}</code>
                  </td>
                  <td>
                    {portLabel(port.data_type)}
                    <small>
                      <code>{port.data_type}</code>
                    </small>
                  </td>
                  <td>{port.unit}</td>
                  <td>{port.required ? "是" : "否"}</td>
                  <td>{port.fields?.length ? port.fields.join("、") : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/** 根据公开 JSON Schema 展示可编辑参数，不读取模型默认私有提示词。 */
export function OperatorParameters({
  schema,
}: {
  schema: Operator["parameters_schema"];
}) {
  const entries = Object.entries(schema.properties ?? {});
  return (
    <section
      id="operator-parameters"
      className="operator-section-doc"
      aria-labelledby="operator-parameters-title"
    >
      <h2 id="operator-parameters-title">
        <Braces size={18} aria-hidden /> 配置参数
      </h2>
      {entries.length === 0 ? (
        <p className="muted">此版本没有公开的可配置参数。</p>
      ) : (
        <div
          className="table-scroll operator-table"
          role="region"
          aria-label="配置参数表格区域"
          tabIndex={0}
        >
          <table className="collection-table" aria-label="配置参数">
            <thead>
              <tr>
                <th scope="col">参数</th>
                <th scope="col">类型</th>
                <th scope="col">必填</th>
                <th scope="col">默认值</th>
                <th scope="col">说明与约束</th>
              </tr>
            </thead>
            <tbody>
              {entries.map(([name, spec]) => (
                <tr key={name}>
                  <td>
                    <code>{name}</code>
                    {spec.title && <small>{spec.title}</small>}
                  </td>
                  <td>{spec.type ?? "—"}</td>
                  <td>{schema.required?.includes(name) ? "是" : "否"}</td>
                  <td>
                    <code>{JSON.stringify(spec.default) ?? "—"}</code>
                  </td>
                  <td>
                    {spec.description || "—"}
                    {spec.enum && (
                      <small>
                        可选值：
                        {spec.enum
                          .map((value) => JSON.stringify(value))
                          .join("、")}
                      </small>
                    )}
                    {spec.minimum !== undefined && (
                      <small>最小值：{spec.minimum}</small>
                    )}
                    {spec.maximum !== undefined && (
                      <small>最大值：{spec.maximum}</small>
                    )}
                    {spec.maxLength !== undefined && (
                      <small>最多 {spec.maxLength} 字符</small>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
