/** 工作台成员可查看令牌，只有平台管理员可创建和撤销。 */
import { jsonBody, request, requestWithoutBody } from "../shared/http";

/** 不包含摘要或者明文的客户令牌资料。 */
export type Token = {
  id: string;
  name: string;
  created_at: string;
  expires_at: string;
};

const tokenPath = "/internal/tokens";

/** 完整值仅供 API Keys 管理页显示。 */
export type DisplayToken = Token & {
  state: "visible" | "unavailable";
  secret?: string;
};

/** 仅在打开管理页时经同源会话取数，禁止缓存。 */
export function displayTokens(signal: AbortSignal) {
  return request<DisplayToken[]>(tokenPath + "/display", {
    method: "POST",
    signal,
  });
}

/** 签发客户令牌。 */
export function issueToken(name: string, days: number) {
  return request<Token & { secret: string }>(
    tokenPath,
    jsonBody("POST", { name, expires_in_days: days }),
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
