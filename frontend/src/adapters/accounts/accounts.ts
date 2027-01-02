/** 控制台账号认证和本人密码操作仅通过同源接口完成。 */
import {
  jsonBody,
  request,
  requestWithoutBody,
  saveLogin,
} from "../shared/http";

/** 控制台公开账号资料，不包含密码或会话摘要。 */
export type Account = {
  id: string;
  email: string;
  name: string;
  role: "platform_admin" | "user";
  disabled: boolean;
  created_at: string;
};

/** 登录凭证和到期时间不进入账号资料。 */
export async function login(email: string, password: string) {
  const { auth_key, expires_at, ...profile } = await request<
    Account & { auth_key: string; expires_at: string }
  >("/internal/auth/login", jsonBody("POST", { email, password }));
  saveLogin(auth_key);
  return profile;
}

/** 查询当前账号；请求中断时不把网络异常视为退出。 */
export function currentAccount(signal: AbortSignal) {
  return request<Account>("/internal/auth/me", { signal });
}

/** 只撤销当前登录 JWT。 */
export function logout() {
  return requestWithoutBody("/internal/auth/logout", { method: "POST" });
}

/** 修改本人密码，成功后撤销该账号的全部登录 JWT。 */
export function changePassword(currentPassword: string, password: string) {
  return requestWithoutBody(
    "/internal/auth/password",
    jsonBody("PUT", { current_password: currentPassword, password }),
  );
}
