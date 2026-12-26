import { send } from "./http";

/** 读取同源 SSE 帧；调用方决定是否从上次接收的序号续订。 */
export async function readEvents(
  path: string,
  signal: AbortSignal,
  handle: (id: number, data: string) => void,
) {
  const response = await send(path, {
    signal,
    headers: { Accept: "text/event-stream" },
  });
  if (response.status === 204) return true;
  if (
    !response.body ||
    !response.headers.get("Content-Type")?.startsWith("text/event-stream")
  ) {
    throw new Error("事件流响应无效。");
  }
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let buffer = "";
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) return false;
      buffer += value;
      let end = buffer.indexOf("\n\n");
      while (end !== -1) {
        const frame = buffer.slice(0, end);
        buffer = buffer.slice(end + 2);
        const lines = frame.split("\n");
        const id = Number(
          lines.find((line) => line.startsWith("id:"))?.slice(3),
        );
        const data = lines
          .filter((line) => line.startsWith("data:"))
          .map((line) => line.slice(5).trimStart());
        if (Number.isSafeInteger(id) && id > 0 && data.length)
          handle(id, data.join("\n"));
        end = buffer.indexOf("\n\n");
      }
      if (buffer.length > 64 * 1024) throw new Error("事件帧超过大小限制。");
    }
  } finally {
    await reader.cancel();
  }
}
