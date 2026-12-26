/** 统一管理目录和详情的读取生命周期，不触发算子执行。 */
"use client";

import { useCallback } from "react";
import {
  getOperatorVersion,
  listOperators,
  type CatalogScope,
} from "../../adapters/operators/catalog";
import { ApiError } from "../../adapters/shared/http";
import { useResource } from "../shared/use-resource";

/** 按当前目录读取算子，切换范围时丢弃上一目录的响应。 */
export function useCatalog(scope: CatalogScope) {
  const load = useCallback(
    (signal: AbortSignal) => listOperators(scope, signal),
    [scope],
  );
  const result = useResource(load);
  return { ...result, items: result.value ?? [] };
}

/** 404 表示当前账号不可见或版本不存在，不提示越权重试。 */
export function useOperatorVersion(operatorID: string, version: string) {
  const load = useCallback(
    async (signal: AbortSignal) => {
      try {
        return await getOperatorVersion(operatorID, version, signal);
      } catch (error) {
        if (error instanceof ApiError && error.status === 404) {
          return null;
        }
        throw error;
      }
    },
    [operatorID, version],
  );
  return useResource(load);
}
