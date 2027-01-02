/** 业务请求只用内存中的 Bearer。新窗口由同源入口恢复，随后通过 /me 核对账号。 */
const change = "pilas.login.changed";
const invalid = "pilas:login-expired";
let current: string | null = null;
let version: string | null = null;
let pending: Promise<void> | undefined;

/** 只在登录、恢复和退出时允许浏览器传递专用 Cookie。 */
async function browserLogin(
  action: "save" | "restore" | "clear",
  token?: string | null,
) {
  const headers = new Headers({ "X-PI-LAS-Login": action });
  if (token) headers.set("Authorization", "Bearer " + token);
  const response = await fetch("/browser-login", {
    method: "POST",
    headers,
    credentials: "same-origin",
    redirect: "error",
    cache: "no-store",
  });
  if (!response.ok) throw new Error("无法同步工作台登录状态。");
  if (action === "clear") return null;
  const { auth_key } = await response.json();
  if (
    auth_key !== null &&
    (typeof auth_key !== "string" || !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(auth_key))
  ) {
    throw new Error("登录 JWT 格式无效。");
  }
  return auth_key as string | null;
}

/** 不在通知中携带凭证，其他页面重新读取当前浏览器登录。 */
function notifyTabs() {
  version = crypto.randomUUID();
  window.localStorage.setItem(change, version);
}

/** 登录后保存一次，避免在每个业务请求中读取 Cookie。 */
export async function saveLogin(token: string) {
  if (!token || (await browserLogin("save", token)) !== token)
    throw new Error("登录凭证未保存。");
  pending = undefined;
  current = token;
  window.sessionStorage.removeItem("pilas.login.jwt");
  notifyTabs();
}

/** 合并同时发生的首次查询，升级前标签页的有效 JWT 仅迁移一次。 */
export function restoreLogin() {
  if (current && version === window.localStorage.getItem(change)) return;
  current = null;
  if (pending) return pending;
  version = window.localStorage.getItem(change);
  const legacy = version
    ? null
    : window.sessionStorage.getItem("pilas.login.jwt");
  const task = browserLogin("restore", legacy)
    .then((token) => {
      if (pending === task) {
        current = token;
        window.sessionStorage.removeItem("pilas.login.jwt");
      }
    })
    .finally(() => {
      if (pending === task) pending = undefined;
    });
  pending = task;
  return task;
}

/** 由统一请求层读取当前页面已经恢复的凭证。 */
export function loginToken() {
  return current;
}

/** 过期、改密或主动退出后立即停止使用原身份。 */
export async function forgetLogin(token: string, expired: boolean) {
  if (token !== current) return;
  current = null;
  if (expired) window.dispatchEvent(new Event(invalid));
  try {
    await browserLogin("clear", token);
  } catch {
    // 网关已经拒绝或撤销此 JWT。恢复时仍须重新经过网关校验。
  }
  if (!current) notifyTabs();
}

/** 当前页面失效时隐藏业务内容。其他标签页更换账号后重建账号上下文。 */
export function watchLogin(onExpired: () => void, onChange: () => void) {
  function changed(event: StorageEvent) {
    if (event.key !== change || event.newValue === version) return;
    pending = undefined;
    current = null;
    onChange();
  }
  window.addEventListener("storage", changed);
  window.addEventListener(invalid, onExpired);
  return () => {
    window.removeEventListener("storage", changed);
    window.removeEventListener(invalid, onExpired);
  };
}
