/** 需要登录的文件通过带 Bearer 的请求下载，地址中不携带凭证。 */
import { useState, type ReactNode } from "react";
import { send } from "../../adapters/shared/http";

type SavePicker = (options: { suggestedName: string }) => Promise<{
  createWritable(): Promise<WritableStream<Uint8Array>>;
}>;

/** 支持文件选择器时直接写入磁盘，其余浏览器使用临时对象地址。 */
export function DownloadButton({
  path,
  className,
  children,
}: {
  path: string;
  className: string;
  children: ReactNode;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function download() {
    setBusy(true);
    setError("");
    try {
      const filename = "lerobot.zip";
      const picker = (window as Window & { showSaveFilePicker?: SavePicker })
        .showSaveFilePicker;
      const file = await picker?.call(window, { suggestedName: filename });
      const response = await send(path);
      if (file && response.body) {
        await response.body.pipeTo(await file.createWritable());
        return;
      }
      const link = document.createElement("a");
      link.href = URL.createObjectURL(await response.blob());
      link.download = filename;
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(link.href), 60_000);
    } catch (e) {
      if (!(e instanceof DOMException && e.name === "AbortError")) {
        setError(e instanceof Error ? e.message : "下载失败，请重试。");
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <button
        type="button"
        className={className}
        onClick={() => void download()}
        disabled={busy}
      >
        {busy ? "正在下载…" : children}
      </button>
      {error && <span role="alert">{error}</span>}
    </>
  );
}
