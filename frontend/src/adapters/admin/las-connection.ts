/** 火山数据湖配置接口只读状态，密钥只随管理员保存请求发送。 */
import { jsonBody, request } from "../shared/http";
import { readAdminSettings } from "./settings-read";

/** 配置页只显示已保存且可解密的密钥状态。 */
type LASSettings = {
  configured: boolean;
  ark_configured: boolean;
};

/** 已配置的密钥留空时保留原值。 */
type LASInput = {
  las_default_api_key: string;
  ark_api_key: string;
};

const path = "/internal/admin/las-connection";

/** 获取当前工作台的连接状态。 */
export function readLASSettings(signal: AbortSignal) {
  return readAdminSettings<LASSettings>(path, signal);
}

/** 原子替换本次填写的密钥。 */
export function saveLASSettings(input: LASInput) {
  return request<LASSettings>(path, jsonBody("PUT", input));
}
