/** 工作台成员可列出和创建令牌，撤销走管理员接口。 */
import { jsonBody, request, requestWithoutBody } from "../shared/http";

/** 不包含摘要或者明文的客户令牌资料。 */
export type Token = { id: string; name: string; created_at: string };

const tokenPath = "/internal/tokens";

/** 读取平台服务令牌列表。 */
export function listTokens(signal: AbortSignal) {
  return request<Token[]>(tokenPath, { signal });
}

/** 签发客户令牌，创建响应仅交付一次凭证。 */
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
