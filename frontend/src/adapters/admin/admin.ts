import type { Account } from "../accounts/accounts";
import { jsonBody, request, requestWithoutBody } from "../shared/http";

/** 存储连接可编辑配置，不包含凭证。 */
export type Grant = {
  id: string;
  bucket: string;
  prefix: string;
  download_origin: string;
  disabled: boolean;
  automation_read: boolean;
  result_only: boolean;
};

/** 服务端连接凭证只出现在写请求。 */
export type GrantInput = Omit<Grant, "id" | "disabled" | "automation_read"> & {
  access_key: string;
  secret_key: string;
};

const usersPath = "/internal/admin/users";

const storagePath = "/internal/admin/storage";

/** 列出平台账号，包括管理员本人。 */
export function listUsers(signal: AbortSignal) {
  return request<Account[]>(usersPath, { signal });
}

/** 签发一次性链接，仅本次响应含令牌。 */
export function issueInvitation(email: string) {
  return request<{ token: string; expires_at: string }>(
    "/internal/admin/invitations",
    jsonBody("POST", { email }),
  );
}

/** 启用或停用普通账号。 */
export function setUserDisabled(id: string, disabled: boolean) {
  return requestWithoutBody(
    usersPath + "/" + encodeURIComponent(id),
    jsonBody("PATCH", { disabled }),
  );
}

/** 列出平台存储连接。 */
export function listConnections(signal: AbortSignal) {
  return request<Grant[]>(storagePath, { signal });
}

/** 创建连接，或更新同一范围的原点与凭证。 */
export function saveConnection(input: GrantInput, id?: string) {
  return requestWithoutBody(
    id ? storagePath + "/" + encodeURIComponent(id) : storagePath,
    jsonBody(id ? "PUT" : "POST", input),
  );
}

/** 启停连接，保留自动化读取设置。 */
export function setConnectionDisabled(id: string, disabled: boolean) {
  return requestWithoutBody(
    storagePath + "/" + encodeURIComponent(id),
    jsonBody("PATCH", { disabled }),
  );
}

/** 单独设置客户 API 的目录读取权限。 */
export function setAutomationRead(id: string, can_read: boolean) {
  return requestWithoutBody(
    storagePath + "/" + encodeURIComponent(id) + "/automation",
    jsonBody("PUT", { can_read }),
  );
}
