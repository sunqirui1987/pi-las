import { jsonBody, request } from "../shared/http";
import { readAdminSettings } from "./settings-read";

/** 平台连接及密钥仅供管理员配置表单回填。 */
export type ModelConnectionSettingsView = {
  configured: boolean;
  base_url: string;
  api_key: string;
  default_model: string;
};

/** 同地址时空密钥保留服务器当前保存的值。 */
export type ModelConnectionSettingsInput = {
  base_url: string;
  api_key: string;
  default_model: string;
};

const path = "/internal/admin/model-connection";

/** 从管理员接口加载当前连接配置。 */
export function readModelConnectionSettings(signal: AbortSignal) {
  return readAdminSettings<ModelConnectionSettingsView>(path, signal);
}

/** 原子替换平台连接；留空是否保留凭证由后端校验。 */
export function saveModelConnectionSettings(
  input: ModelConnectionSettingsInput,
) {
  return request<ModelConnectionSettingsView>(path, jsonBody("PUT", input));
}
