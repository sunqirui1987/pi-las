/** 展示和复制代码示例或任务结果；不读取剪贴板。 */
import "./code-block.css";
import { Copy } from "lucide-react";
import { useState } from "react";

/** 标记示例语言，并为复制成功或失败提供反馈。 */
export function CodeBlock({
  language,
  code,
  label,
  copyText = code,
}: {
  language: string;
  code: string;
  label: string;
  /** 有展示格式时，可指定复制的原始文本。 */
  copyText?: string;
}) {
  const [status, setStatus] = useState("");

  /** 仅在用户主动点击时写入文本，失败时保留手动复制。 */
  async function copy() {
    setStatus("");
    try {
      await navigator.clipboard.writeText(copyText);
      setStatus("已复制");
    } catch {
      setStatus("复制失败，请手动选择代码。");
    }
  }

  return (
    <div className="code-block">
      <div className="code-block-bar">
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
      <span className="code-copy-status" role="status">
        {status}
      </span>
    </div>
  );
}
