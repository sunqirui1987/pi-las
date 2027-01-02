/** 控制台账号认证和本人密码操作仅通过同源接口完成。 */
import { saveLogin, restoreLogin } from "../shared/browser-login";
import { jsonBody, request, requestWithoutBody } from "../shared/http";
export { watchLogin } from "../shared/browser-login";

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
  try {
    await saveLogin(auth_key);
  } catch (error) {
    // 浏览器无法保存时只回收刚签发的登录，不能影响之前的账号。
    if (auth_key)
      await fetch("/internal/auth/logout", {
        method: "POST",
        headers: { Authorization: "Bearer " + auth_key },
        credentials: "omit",
        redirect: "error",
        cache: "no-store",
      }).catch(() => {});
    throw error;
  }
  return profile;
}

/** 查询当前账号；请求中断时不把网络异常视为退出。 */
export async function currentAccount(signal: AbortSignal) {
  await restoreLogin();
  signal.throwIfAborted();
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
