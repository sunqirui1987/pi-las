import type { Account } from "../accounts/accounts";
import { jsonBody, request, requestWithoutBody } from "../shared/http";

/** 存储连接创建后用途固定，结果存储不用于录制读取。 */
export type StoragePurpose = "recording" | "result";

/** 存储列表只展示范围、用途和状态。 */
export type Grant = {
  id: string;
  bucket: string;
  prefix: string;
  purpose: StoragePurpose;
  disabled: boolean;
};

/** 存储连接的下载地址和完整密钥对。 */
type ConnectionAccess = {
  s3_endpoint: string;
  download_domain: string;
  access_key: string;
  secret_key: string;
};

/** 管理员读取编辑配置时，标记已保存的密钥是否需要重填。 */
export type ConnectionSettings = ConnectionAccess & {
  credentials_need_update: boolean;
};

/** 保存连接时同时提交不可变的范围、用途和当前访问配置。 */
export type GrantInput = Omit<Grant, "id" | "disabled"> & ConnectionAccess;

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

/** 打开管理员配置弹窗时按连接读取密钥，不随列表预取。 */
export function readConnectionSettings(id: string, signal: AbortSignal) {
  return request<ConnectionSettings>(
    storagePath + "/" + encodeURIComponent(id),
    {
      signal,
    },
  );
}

/** 创建连接，或更新同一范围的原点与凭证。 */
export function saveConnection(input: GrantInput, id?: string) {
  return requestWithoutBody(
    id ? storagePath + "/" + encodeURIComponent(id) : storagePath,
    jsonBody(id ? "PUT" : "POST", input),
  );
}

/** 启用或停用连接及其目录访问。 */
export function setConnectionDisabled(id: string, disabled: boolean) {
  return requestWithoutBody(
    storagePath + "/" + encodeURIComponent(id),
    jsonBody("PATCH", { disabled }),
  );
}
