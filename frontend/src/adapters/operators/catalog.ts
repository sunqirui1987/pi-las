/** 读取工作台算子目录和后端声明的示例，不访问模型服务。 */
import { request } from "../shared/http";

/** 广场卡片使用的公开信息。 */
export interface OperatorSummary {
  operator_id: string;
  name: string;
  description: string;
  category: string;
  icon?: string;
}

/** 字段说明用于阅读文档，运行规则由算子自己校验。 */
export interface OperatorParameter {
  name: string;
  type: string;
  required?: boolean;
  description: string;
}

/** 详情提供文档、可编辑示例和当前普通运行资格。 */
export interface OperatorDetailData extends OperatorSummary {
  input_type: string;
  parameters?: OperatorParameter[];
  example_input: unknown;
  example_output: unknown;
  input_hint?: string;
  output_hint?: string;
  external_data?: string;
  external_action?: string;
  json_result_field?: string;
  example_model_field?: string;
  availability: "AVAILABLE" | "UNAVAILABLE";
}

/** API 文档和在线测试使用同一份完整请求。 */
export function operatorSubmitExample(item: OperatorDetailData) {
  return { operator_id: item.operator_id, data: item.example_input };
}

/** 生成控制台详情路径，与后端使用同一个算子 ID。 */
export function operatorPath(id: string) {
  return "/operators/" + encodeURIComponent(id);
}

/** 通过当前登录态读取完整定义。 */
export function getOperator(id: string, signal: AbortSignal) {
  return request<OperatorDetailData>("/internal" + operatorPath(id), {
    signal,
  });
}

/** 分页读取单个目录，保留其各自的协议类型。 */
async function listDirectory<T>(path: string, signal: AbortSignal) {
  const items: T[] = [];
  let cursor: string | undefined;
  do {
    const params = new URLSearchParams({ limit: "100" });
    if (cursor) params.set("cursor", cursor);
    const page: { items: T[]; next_cursor?: string } = await request(
      path + "?" + params,
      { signal },
    );
    items.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return items;
}

/** 查看独立算子的已登记卡片。 */
export function listOperators(signal: AbortSignal) {
  return listDirectory<OperatorSummary>("/internal/operators", signal);
}
