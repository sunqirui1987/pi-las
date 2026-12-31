/** 控制台账号认证和本人密码操作仅通过同源接口完成。 */
import { jsonBody, request, requestWithoutBody } from "../shared/http";

/** 控制台公开账号资料，不包含密码或会话摘要。 */
export type Account = {
  id: string;
  email: string;
  name: string;
  role: "platform_admin" | "user";
  disabled: boolean;
  created_at: string;
};

/** 用邮箱密码向后端换取 Cookie，前端不接触会话值。 */
export function login(email: string, password: string) {
  return request<Account>(
    "/internal/auth/login",
    jsonBody("POST", { email, password }),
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

/** 修改本人密码，成功后后端已撤销会话并清除 Cookie。 */
export function changePassword(currentPassword: string, password: string) {
  return requestWithoutBody(
    "/internal/auth/password",
    jsonBody("PUT", { current_password: currentPassword, password }),
  );
}
