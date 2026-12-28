import { jsonBody, request } from "../shared/http";
import { readAdminSettings } from "./settings-read";

/** 平台连接资料仅在管理员接口可见，不包含密钥。 */
export type ModelConnectionSettingsView = {
  configured: boolean;
  base_url: string;
  default_model: string;
};

/** 密钥只由用户输入，并随同源写请求提交。 */
export type ModelConnectionSettingsInput = {
  base_url: string;
  api_key: string;
  default_model: string;
};

const path = "/internal/admin/model-connection";

/** 获取不含凭证的配置。 */
export function readModelConnectionSettings(signal: AbortSignal) {
  return readAdminSettings<ModelConnectionSettingsView>(path, signal);
}

/** 原子替换平台连接；留空是否保留凭证由后端校验。 */
export function saveModelConnectionSettings(
  input: ModelConnectionSettingsInput,
) {
  return request<ModelConnectionSettingsView>(path, jsonBody("PUT", input));
}
