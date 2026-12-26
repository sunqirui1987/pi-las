import { ApiError, request } from "../shared/http";

/** 全局配置为空也应返回 200；404 表示当前网关不提供该管理路由。 */
export async function readAdminSettings<T>(path: string, signal: AbortSignal) {
  try {
    return await request<T>(path, { signal });
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) {
      throw new ApiError(
        404,
        "当前 Go 网关不提供此配置接口，请检查网关版本并启动新版服务。",
      );
    }
    throw error;
  }
}
