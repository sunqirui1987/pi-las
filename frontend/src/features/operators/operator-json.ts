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
