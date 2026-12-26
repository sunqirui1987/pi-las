import { jsonBody, request } from "../shared/http";
import { readAdminSettings } from "./settings-read";

/** 平台连接资料仅在管理员接口可见，不包含密钥。 */
export type AgentSettingsView = {
  configured: boolean;
  base_url: string;
};

/** 密钥只由用户输入，并随同源写请求提交。 */
export type AgentSettingsInput = {
  base_url: string;
  api_key: string;
};

const path = "/internal/admin/managed-agents";

/** 获取不含凭证的配置。 */
export function readAgentSettings(signal: AbortSignal) {
  return readAdminSettings<AgentSettingsView>(path, signal);
}

/** 原子替换平台连接；留空是否保留凭证由后端校验。 */
export function saveAgentSettings(input: AgentSettingsInput) {
  return request<AgentSettingsView>(path, jsonBody("PUT", input));
}
