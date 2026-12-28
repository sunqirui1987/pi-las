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

/** 只检查 JSON 语法，提交仍使用原文，避免改变数字精度和参数结构。 */
export function validateTestJSON(draft: string) {
  try {
    JSON.parse(draft);
    return "";
  } catch {
    return "请输入有效的 JSON。";
  }
}
