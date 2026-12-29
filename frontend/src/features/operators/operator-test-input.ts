/** 准备在线测试的 JSON 草稿；业务字段仍由算子在受理时校验。 */
import type { OperatorDetailData } from "../../adapters/operators/catalog";
import { formatJSON, jsonObject } from "./operator-json";

/** 使用算子示例初始化编辑区；没有默认模型时清空示例中的占位值。 */
export function initialTestDraft(item: OperatorDetailData) {
  const sample = jsonObject(item.example_input);
  if (sample && item.example_model_field) {
    return formatJSON({ ...sample, [item.example_model_field]: "" });
  }
  return formatJSON(item.example_input) ?? "";
}

/** 在弹出外发确认前检查公开契约。提交仍使用原始 JSON，以免损失数字精度。 */
export function validateTestJSON(
  draft: string,
  item: Pick<OperatorDetailData, "input_type" | "example_model_field">,
) {
  if (new TextEncoder().encode(draft.trim()).byteLength > 512 * 1024) {
    return "输入 JSON 不能超过 512 KiB。";
  }
  let data: unknown;
  try {
    data = JSON.parse(draft);
  } catch {
    return "请输入有效的 JSON。";
  }
  if (!matchesType(data, draft, item.input_type)) {
    return "输入应为 JSON " + item.input_type + " 类型。";
  }
  if (item.example_model_field) {
    const model = jsonObject(data)?.[item.example_model_field];
    if (typeof model !== "string" || !model.trim()) {
      return "请填写模型 ID 后再运行。";
    }
  }
  return "";
}

/** 区分数组、空值和对象。整数按原文字面量判断，与后端禁止小数和指数的规则一致。 */
function matchesType(data: unknown, draft: string, type: string) {
  switch (type) {
    case "null":
      return data === null;
    case "array":
      return Array.isArray(data);
    case "object":
      return jsonObject(data) !== undefined;
    case "integer":
      return typeof data === "number" && !/[eE.]/.test(draft);
    default:
      return typeof data === type;
  }
}
