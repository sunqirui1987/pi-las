/** 仅在同源标签页间保存登录 JWT。工作台权限和有效期始终由 Go 网关校验。 */
import { NextRequest, NextResponse } from "next/server";

const headers = { "Cache-Control": "private, no-store" };
const path = "/browser-login";

/** 只允许本站脚本显式访问，禁止直接导航、表单和跨站调用。 */
export async function POST(request: NextRequest) {
  const origin = request.headers.get("origin");
  const action = request.headers.get("x-pi-las-login");
  if (
    !origin ||
    request.headers.get("sec-fetch-site") !== "same-origin" ||
    !["save", "restore", "clear"].includes(action ?? "")
  ) {
    return new NextResponse(null, { status: 403, headers });
  }
  // 同一主机可以运行多个实例，按浏览器原点隔离 Cookie 名称。
  const name = "pilas_jwt_" + Buffer.from(origin).toString("base64url");
  const stored = request.cookies.get(name)?.value;
  const key = request.headers
    .get("authorization")
    ?.match(/^Bearer ([\w-]+\.[\w-]+\.[\w-]+)$/)?.[1];
  if (action === "restore" && (stored || !key)) {
    return NextResponse.json({ auth_key: stored ?? null }, { headers });
  }
  if (!key || key.length > 2048)
    return new NextResponse(null, { status: 400, headers });
  const cookie = {
    httpOnly: true,
    secure: origin.startsWith("https://"),
    sameSite: "strict" as const,
    path,
  };
  if (action === "clear") {
    const response = new NextResponse(null, { status: 204, headers });
    // 旧请求的 401 不能清除其他标签页刚签发的 JWT。
    if (stored === key)
      response.cookies.set(name, "", { ...cookie, maxAge: 0 });
    return response;
  }
  // exp 只决定浏览器保存上限，不能用来授予权限。迁移旧标签页时也不续期。
  let expires: number;
  try {
    expires = JSON.parse(
      Buffer.from(key.split(".")[1], "base64url").toString("utf8"),
    ).exp;
  } catch {
    return new NextResponse(null, { status: 400, headers });
  }
  const maxAge = Math.min(12 * 3600, expires - Math.floor(Date.now() / 1000));
  if (!Number.isSafeInteger(expires) || maxAge <= 0) {
    return NextResponse.json({ auth_key: null }, { headers });
  }
  const response = NextResponse.json({ auth_key: key }, { headers });
  response.cookies.set(name, key, { ...cookie, maxAge });
  return response;
}
