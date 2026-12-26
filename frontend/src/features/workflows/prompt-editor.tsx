/** 展开当前节点的提示词；只在确认后更新草稿参数。 */
import { useState } from "react";
import { Modal } from "../../components/modal";

/** 长提示词编辑支持取消；取消和关闭都保留原值。 */
export function PromptEditor({
  title,
  initial,
  placeholder,
  limit,
  onApply,
  onClose,
}: {
  title: string;
  initial: string;
  placeholder: string;
  limit?: number;
  onApply: (value: string) => void;
  onClose: () => void;
}) {
  const [value, setValue] = useState(initial);
  return (
    <Modal wide title={"编辑" + title} onClose={onClose}>
      <form
        className="expanded-prompt"
        onSubmit={(event) => {
          event.preventDefault();
          onApply(value);
        }}
      >
        <textarea
          data-initial-focus
          aria-label={title}
          rows={12}
          maxLength={limit}
          value={value}
          placeholder={placeholder}
          onChange={(event) => setValue(event.currentTarget.value)}
        />
        <div className="modal-actions">
          {limit !== undefined && (
            <small className="muted">
              {value.length} / {limit}
            </small>
          )}
          <button type="button" onClick={onClose}>
            取消
          </button>
          <button className="primary" type="submit">
            应用提示词
          </button>
        </div>
      </form>
    </Modal>
  );
}
