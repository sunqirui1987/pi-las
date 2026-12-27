/** 算子适配器读取账号可见的公开目录和指定版本，不访问模型服务。 */
import { request } from "../shared/http";

/** 公开端口定义，不含读取或写入地址。 */
export interface Port {
  data_type: string;
  unit: string;
  required: boolean;
  fields: string[] | null;
}

/** 参数编辑器消费的公开 JSON Schema 注解和标量约束。 */
export interface ParameterSpec {
  title?: string;
  description?: string;
  type?: string;
  default?: unknown;
  enum?: (string | number | boolean | null)[];
  minimum?: number;
  maximum?: number;
  minLength?: number;
  maxLength?: number;
  "x-ui"?: "prompt";
}

/** 可选用的公开算子版本，不包含运行位置和凭证。 */
export interface Operator {
  operator_id: string;
  version: string;
  name: string;
  description: string;
  source: "BUILTIN";
  availability: "AVAILABLE" | "UNAVAILABLE";
  category?: string;
  external_data?: string;
  inputs: Record<string, Port>;
  outputs: Record<string, Port>;
  parameters_schema: {
    properties?: Record<string, ParameterSpec>;
    required?: string[];
  };
}

/** 广场显示代码算子，画布另外提供数据集输入节点。 */
export type CatalogScope = "gallery" | "canvas";

/** 生成控制台路由和两套查询协议共用的精确版本路径。 */
export function operatorVersionPath(operatorID: string, version: string) {
  return (
    "/operators/" +
    encodeURIComponent(operatorID) +
    "/versions/" +
    encodeURIComponent(version)
  );
}

/** 通过登录态读取版本，不从列表缓存推断权限或最新版本。 */
export function getOperatorVersion(
  operatorID: string,
  version: string,
  signal: AbortSignal,
) {
  return request<Operator>(
    "/internal" + operatorVersionPath(operatorID, version),
    { signal },
  );
}

/** 分页读取公开目录；广场和画布添加菜单共用代码目录。 */
export async function listOperators(scope: CatalogScope, signal: AbortSignal) {
  const path =
    scope === "canvas" ? "/internal/operators/canvas" : "/internal/operators";
  const items: Operator[] = [];
  let cursor: string | undefined;
  do {
    const params = new URLSearchParams({ limit: "100" });
    if (cursor) params.set("cursor", cursor);
    const page: { items: Operator[]; next_cursor?: string } = await request(
      path + "?" + params,
      { signal },
    );
    items.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return items;
}
