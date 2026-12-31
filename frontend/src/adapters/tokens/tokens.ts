/** 工作台成员可列出和创建令牌，撤销走管理员接口。 */
import { jsonBody, request, requestWithoutBody } from "../shared/http";

/** 不包含摘要或者明文的客户令牌资料。 */
export type Token = {
  id: string;
  name: string;
  created_at: string;
};

const tokenPath = "/internal/tokens";

/** 读取平台服务令牌列表。 */
export function listTokens(signal: AbortSignal) {
  return request<Token[]>(tokenPath, { signal });
}

/** 仅供凭证管理和已关联版本的调用示例展示，业务选择器只能读取 Token。 */
export type DisplayToken = Token & {
  state: "visible" | "private" | "missing" | "unavailable";
  secret?: string;
};

/** 仅在打开管理页时经同源会话取数，禁止缓存。 */
export function displayTokens(signal: AbortSignal) {
  return request<DisplayToken[]>(tokenPath + "/display", {
    method: "POST",
    signal,
  });
}

/** 调用页只取当前关联的一条，撤销、编号不符或响应范围异常时不使用任何密钥。 */
export async function displayBoundToken(id: string, signal: AbortSignal) {
  const items = await request<DisplayToken[]>(
    tokenPath + "/" + encodeURIComponent(id) + "/display",
    { method: "POST", signal },
  );
  if (items.length !== 1 || items[0].id !== id) {
    throw new Error("关联的 API Key 已失效，请检查关联。");
  }
  return items[0];
}

/** 管理员验证旧原值并加密保存，不能替换或重新签发。 */
export function restoreToken(id: string, secret: string) {
  return requestWithoutBody(
    "/internal/admin/tokens/" + encodeURIComponent(id) + "/secret",
    jsonBody("PUT", { secret }),
  );
}

/** 签发客户令牌。 */
export function issueToken(name: string) {
  return request<Token & { secret: string }>(
    tokenPath,
    jsonBody("POST", { name }),
  );
}

/** 撤销指定的平台服务令牌。 */
export function revokeToken(id: string) {
  return requestWithoutBody(
    "/internal/admin/tokens/" + encodeURIComponent(id),
    {
      method: "DELETE",
    },
  );
}
