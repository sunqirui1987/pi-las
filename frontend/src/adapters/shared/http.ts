/** 控制台只消费服务端已经脱敏的错误字段。 */
export interface ApiProblem {
  message?: string;
  code?: string;
  field?: string;
  request_id?: string;
  node_id?: string;
  run_id?: string;
  affected_episodes?: number;
}

/** ApiError 只保留允许展示的 HTTP 状态和后端诊断。 */
export class ApiError extends Error {
  /** 构造可用于区分权限、冲突和传输中断的错误。 */
  constructor(
    readonly status: number,
    message: string,
    readonly problem: ApiProblem = {},
  ) {
    super(message);
  }
}

/** 发起同源请求；重放策略由业务层决定。 */
export async function request<T>(
  path: string,
  options?: RequestInit,
): Promise<T> {
  const response = await send(path, options);
  return response.json() as Promise<T>;
}

/** 执行无响应体写操作，使用相同的授权和错误处理策略。 */
export async function requestWithoutBody(path: string, options: RequestInit) {
  await send(path, options);
}

const loginStorage = "pilas.login.jwt";

/** 同一标签页刷新后保留登录，其他登录可独立退出。 */
export function saveLogin(token: string) {
  if (!/^[A-Za-z0-9_-]+(?:[.][A-Za-z0-9_-]+){2}$/.test(token)) {
    throw new Error("工作台未返回登录 JWT，请检查网关版本。");
  }
  window.sessionStorage.setItem(loginStorage, token);
}

/** 统一请求凭证和错误映射，不要求成功响应一定有 JSON。 */
export async function send(
  path: string,
  options?: RequestInit,
): Promise<Response> {
  if (!path.startsWith("/internal/")) throw new Error("工作台请求地址无效。");
  const storage =
    typeof window === "undefined" ? undefined : window.sessionStorage;
  const key =
    path === "/internal/auth/login" ? null : storage?.getItem(loginStorage);
  const headers = new Headers(options?.headers);
  if (key) headers.set("Authorization", "Bearer " + key);
  const response = await fetch(path, {
    ...options,
    cache: "no-store",
    headers,
    credentials: "omit",
    redirect: "error",
  });
  // 旧请求迟到的响应不能清除刚刚登录的另一份凭证。
  if (
    key &&
    (response.status === 401 ||
      (response.ok &&
        (path === "/internal/auth/logout" ||
          path === "/internal/auth/password"))) &&
    storage?.getItem(loginStorage) === key
  ) {
    storage.removeItem(loginStorage);
  }
  if (!response.ok) {
    const detail: ApiProblem | null = await response.json().catch(() => null);
    throw new ApiError(
      response.status,
      detail?.message ?? "请求失败，请重试。",
      detail ?? {},
    );
  }
  return response;
}

/** 为一次逻辑编辑生成幂等参数，重试时复用调用方保存的键。 */
export function jsonWrite(
  method: "POST" | "PUT" | "PATCH",
  key: string,
  payload: unknown,
): RequestInit {
  const options = jsonBody(method, payload);
  const headers = new Headers(options.headers);
  headers.set("Idempotency-Key", key);
  return { ...options, headers };
}

/** 编码普通 JSON 表单，避免把幂等策略混入管理接口。 */
export function jsonBody(
  method: "POST" | "PUT" | "PATCH",
  payload: unknown,
): RequestInit {
  return {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  };
}
