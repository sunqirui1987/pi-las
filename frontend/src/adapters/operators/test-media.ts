/** 单文件只提交给同源网关，原始文件名、密钥和目标对象路径不参与上传协议。 */
import { request } from "../shared/http";

/** 返回工作台为本次文件签发的临时读取地址。 */
export function uploadTestMedia(
  connectionID: string,
  file: File,
  format: string,
  signal: AbortSignal,
) {
  return request<{ url: string }>("/internal/operators/test-media", {
    method: "POST",
    headers: {
      "Content-Type": "application/octet-stream",
      "X-Recording-ID": connectionID,
      "X-File-Format": format,
    },
    body: file,
    signal,
  });
}
