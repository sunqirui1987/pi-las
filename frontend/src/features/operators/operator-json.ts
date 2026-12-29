/** 提供示例、输入和回执共用的 JSON 展示工具。 */

/** 将对象与数组、标量区分开。 */
export function jsonObject(
  value: unknown,
): Record<string, unknown> | undefined {
  if (typeof value === "object" && value !== null && !Array.isArray(value)) {
    return value as Record<string, unknown>;
  }
  return undefined;
}

/** JSON 示例按契约保留字符串、数组和空值的原有形式。 */
export function formatJSON(value: unknown) {
  return JSON.stringify(value, null, 2);
}

/** 为已校验的 JSON 原文换行，只调整字符串之外的空白，保留数字字面量。 */
export function formatJSONText(source: string) {
  let depth = 0;
  return source.replace(
    /"(?:[^"\\]|\\.)*"|\{\s*\}|\[\s*\]|[{}[\],:]|\s+/g,
    (token) => {
      switch (token) {
        case "{":
        case "[":
          depth++;
          return token + "\n" + "  ".repeat(depth);
        case "}":
        case "]":
          depth--;
          return "\n" + "  ".repeat(depth) + token;
        case ",":
          return ",\n" + "  ".repeat(depth);
        case ":":
          return ": ";
        default:
          return token.trim();
      }
    },
  );
}
