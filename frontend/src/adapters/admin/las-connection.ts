/** 火山数据湖密钥仅在管理员配置页读取和保存。 */
import { jsonBody, request } from "../shared/http";
import { readAdminSettings } from "./settings-read";

/** 读取和保存均回填当前工作台可解密的凭证。 */
type LASSettings = LASInput & {
  configured: boolean;
};

/** 管理员提交的非空密钥。 */
type LASInput = {
  las_default_api_key: string;
};

const path = "/internal/admin/las-connection";

/** 获取当前工作台的管理员表单。 */
export function readLASSettings(signal: AbortSignal) {
  return readAdminSettings<LASSettings>(path, signal);
}

/** 原子替换本次填写的密钥。 */
export function saveLASSettings(input: LASInput) {
  return request<LASSettings>(path, jsonBody("PUT", input));
}
