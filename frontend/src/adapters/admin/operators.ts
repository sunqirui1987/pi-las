import type { Operator } from "../operators/catalog";
import {
  jsonBody,
  jsonWrite,
  request,
  requestWithoutBody,
} from "../shared/http";

/** 普通 API 登记服务地址；数据集端口由网关固定。 */
type ApiOperatorInput = {
  name: string;
  base_url: string;
};

/** 大模型登记提交名称、模型 ID 和提示词；平台凭证由后端读取。 */
export type OperatorInput =
  | { kind: "http"; form: ApiOperatorInput }
  | {
      kind: "managed";
      form: { name: string; model_id: string; prompt: string };
    };

/** 由网关读取 Modelink 公开目录，浏览器不向外部服务传递密钥。 */
export function listManagedModels(signal: AbortSignal) {
  return request<string[]>("/internal/admin/operators/managed/models", {
    signal,
  });
}

/** 读取后台已登记的不可变版本。 */
export function listManagedOperators(signal: AbortSignal) {
  return request<Operator[]>("/internal/admin/operators", { signal });
}

/** 由网关探测固定健康接口，不执行或发布算子。 */
export function testOperatorConnection(baseURL: string) {
  return requestWithoutBody(
    "/internal/admin/operators/test-connection",
    jsonBody("POST", { base_url: baseURL }),
  );
}

/** 同一逻辑登记请求用同一个幂等键重放。 */
export function registerOperator(input: OperatorInput, key: string) {
  const route = input.kind === "managed" ? "/managed" : "";
  return request<Operator>(
    "/internal/admin/operators" + route,
    jsonWrite("POST", key, input.form),
  );
}
