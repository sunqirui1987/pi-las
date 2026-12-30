/** 统一管理目录和详情的读取生命周期，不触发算子执行。 */
"use client";

import { useCallback, useEffect } from "react";
import { getOperator, listOperators } from "../../adapters/operators/catalog";
import { ApiError } from "../../adapters/shared/http";
import { useResource } from "../shared/use-resource";

/** 从另一标签页配置完成返回时刷新，沿用原有草稿与任务轮询。 */
function useSetupRefresh(missing: boolean, refresh: () => void) {
  useEffect(() => {
    if (!missing) {
      return;
    }
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, [missing, refresh]);
}

/** 读取广场目录，不触发执行。 */
export function useCatalog() {
  const result = useResource(listOperators);
  useSetupRefresh(
    Boolean(result.value?.some((item) => item.missing_connection)),
    result.refresh,
  );
  return { ...result, items: result.value ?? [] };
}

/** 404 表示当前账号不可见或算子不存在，不提示越权重试。 */
export function useOperatorDetail(operatorID: string) {
  const load = useCallback(
    async (signal: AbortSignal) => {
      try {
        return await getOperator(operatorID, signal);
      } catch (error) {
        if (error instanceof ApiError && error.status === 404) {
          return null;
        }
        throw error;
      }
    },
    [operatorID],
  );
  const result = useResource(load);
  useSetupRefresh(Boolean(result.value?.missing_connection), result.refresh);
  return result;
}
