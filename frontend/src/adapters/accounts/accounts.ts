import { request, requestWithoutBody } from "../shared/http";

/** 控制台公开账号资料，不包含密码或会话摘要。 */
export type Account = {
  id: string;
  email: string;
  name: string;
  role: "platform_admin" | "user";
  disabled: boolean;
  created_at: string;
};

/** 编码账号写操作；浏览器自动附加原点和会话 Cookie。 */
function json(method: "POST", payload: unknown): RequestInit {
  return {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  };
}

/** 用邮箱密码向后端换取 Cookie，前端不接触会话值。 */
export function login(email: string, password: string) {
  return request<Account>(
    "/internal/auth/login",
    json("POST", { email, password }),
  );
}

/** 查询当前账号；请求中断时不把网络异常视为退出。 */
export function currentAccount(signal: AbortSignal) {
  return request<Account>("/internal/auth/me", { signal });
}

/** 撤销当前会话，服务端同时清理浏览器 Cookie。 */
export function logout() {
  return requestWithoutBody("/internal/auth/logout", { method: "POST" });
}

/** 兑换邮箱已固定的一次性链接，不同时登录。 */
export function acceptInvitation(
  token: string,
  name: string,
  password: string,
) {
  return requestWithoutBody(
    "/internal/auth/invitations/accept",
    json("POST", { token, name, password }),
  );
}

/** 登录页仅查询是否等待部署者设置，不获取任何配置或设置码。 */
export function setupStatus(signal: AbortSignal) {
  return request<{ required: boolean }>("/internal/auth/setup", { signal });
}

/** 首次设置凭证只放在同源请求体中，成功后仍走普通登录。 */
export function setupAdmin(code: string, email: string, password: string) {
  return requestWithoutBody(
    "/internal/auth/setup",
    json("POST", { code, email, password }),
  );
}
