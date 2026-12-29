/** 准备在线测试的 JSON 草稿；业务字段仍由算子在受理时校验。 */
import type { OperatorDetailData } from "../../adapters/operators/catalog";
import { formatJSON, jsonObject } from "./operator-json";

/** 使用算子示例初始化编辑区；没有默认模型时清空示例中的占位值。 */
export function initialTestDraft(item: OperatorDetailData) {
  const input = item.example_input;
  const sample = jsonObject(input);
  if (sample && item.example_model_field) {
    return formatJSON({ ...sample, [item.example_model_field]: "" });
  }
  return formatJSON(input) ?? "";
}

/** 在弹出外发确认前检查公开契约。提交仍使用原始 JSON，以免损失数字精度。 */
export function validateTestJSON(
  draft: string,
  item: Pick<
    OperatorDetailData,
    "input_type" | "example_model_field" | "parameters"
  >,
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
  for (const field of item.parameters ?? []) {
    if (field.format !== "tos_directory") {
      continue;
    }
    const output = jsonObject(data)?.[field.name];
    if (output === undefined && !field.required) {
      continue;
    }
    if (
      typeof output !== "string" ||
      !/^tos:\/\/[a-z0-9][a-z0-9.-]*[a-z0-9]\/+[^/?#\s\\][^?#\s\\]*$/.test(
        output,
      ) ||
      output.split("/").some((part) => part === "." || part === "..")
    ) {
      return (
        field.name +
        " 须填写可读写的 tos://bucket/path 目录，不能使用七牛云地址、查询参数或片段。"
      );
    }
    if (output.startsWith("tos://your-bucket/")) {
      return (
        "请将 " +
        field.name +
        " 中的示例桶 your-bucket 换成已授权的火山 TOS 桶。"
      );
    }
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
