/** 复制公开代码示例；不读取剪贴板或任何凭证。 */
import { Copy } from "lucide-react";
import { useState } from "react";

/** 标记示例语言，并为复制成功或失败提供反馈。 */
export function OperatorCode({
  language,
  code,
  label,
}: {
  language: string;
  code: string;
  label: string;
}) {
  const [status, setStatus] = useState("");

  /** 仅在用户主动点击时写入当前示例，失败时保留手动复制。 */
  async function copy() {
    setStatus("");
    try {
      await navigator.clipboard.writeText(code);
      setStatus("已复制");
    } catch {
      setStatus("复制失败，请手动选择代码。");
    }
  }

  return (
    <div className="operator-code">
      <div className="operator-code-bar">
        <span>{language}</span>
        <button
          className="icon-button"
          type="button"
          aria-label={label}
          onClick={() => void copy()}
        >
          <Copy size={14} aria-hidden /> 复制
        </button>
      </div>
      <pre tabIndex={0} aria-label={label.replace("复制", "")}>
        <code>{code}</code>
      </pre>
      <span className="operator-copy-status" role="status">
        {status}
      </span>
    </div>
  );
}
